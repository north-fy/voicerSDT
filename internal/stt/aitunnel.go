package stt

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"github.com/north/voicer/internal/audio"
)

// AITunnel accepts complete WAV files. Keep segmentation independent of HTTP
// latency and send phrases sequentially so replies stay in conversation order.
type AITunnel struct {
	transport               http.RoundTripper
	key, language, endpoint string
	pcm                     chan inputPacket
	done                    <-chan struct{}
	cancel                  context.CancelFunc
}

func NewAITunnel(key, language string) *AITunnel {
	return &AITunnel{key: key, language: language, endpoint: "https://api.aitunnel.ru/v1/audio/transcriptions", pcm: make(chan inputPacket, 40)}
}

func NewCloud(token, endpoint string, transport http.RoundTripper) *AITunnel {
	t := NewAITunnel(token, "ru")
	t.endpoint = endpoint
	t.transport = transport
	return t
}

type inputPacket struct {
	pcm     []byte
	barrier chan error
}
type phraseJob struct {
	pcm     []byte
	barrier chan error
}
type previewResult struct {
	sequence int
	text     string
}

func (t *AITunnel) Write(p []byte) {
	select {
	case t.pcm <- inputPacket{pcm: p}:
	default:
	}
}

// Flush places a fence behind already received packets. The callback for the
// last final transcript must have returned before the answer reads its context.
func (t *AITunnel) Flush(ctx context.Context) error {
	done := make(chan error, 1)
	select {
	case t.pcm <- inputPacket{barrier: done}:
	case <-ctx.Done():
		return ctx.Err()
	case <-t.done:
		return context.Canceled
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-t.done:
		return context.Canceled
	}
}

func (t *AITunnel) Close() {
	if t.cancel != nil {
		t.cancel()
	}
}

func (t *AITunnel) Start(parent context.Context, event func(Event), status func(Status)) error {
	if t.key == "" {
		return &Error{Code: CodeKeyMissing, Message: "Нет ключа AITunnel для Nova-3"}
	}
	ctx, cancel := context.WithCancel(parent)
	t.cancel = cancel
	t.done = ctx.Done()
	phrases := make(chan phraseJob, 4)
	ready := Status{State: StatusConnected, Message: "AITunnel · Nova-3 · предварительный текст"}
	status(ready)
	// Serialize final events and previews. An old preview can never overwrite
	// a newer final, even if the HTTP responses arrive out of order.
	previews := make(chan previewResult, 1)
	go t.segment(ctx, phrases, previews)
	go func() {
		defer cancel()
		var lastErr error
		completed := 0
		for {
			select {
			case <-ctx.Done():
				return
			case preview := <-previews:
				if preview.sequence == completed && preview.text != "" {
					event(Event{Text: preview.text})
				}
			case job := <-phrases:
				if job.barrier != nil {
					job.barrier <- lastErr
					continue
				}
				text, err := t.transcribe(ctx, job.pcm)
				completed++
				if ctx.Err() != nil {
					return
				}
				lastErr = err
				if err != nil {
					event(Event{Final: true})
					status(Status{State: StatusError, Message: err.Error()})
					continue
				}
				status(ready)
				event(Event{Text: text, Final: true, Duration: float64(len(job.pcm)) / (audio.SampleRate * audio.BytesPerSample)})
			}
		}
	}()
	return nil
}

func (t *AITunnel) segment(ctx context.Context, out chan<- phraseJob, previews chan<- previewResult) {
	const second = audio.SampleRate * audio.BytesPerSample
	var phrase, previous []byte
	var lastVoice time.Time
	sequence := 0
	nextPreview := second
	slot := make(chan struct{}, 1)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	enqueue := func(job phraseJob) {
		select {
		case out <- job:
		case <-ctx.Done():
		}
	}
	flush := func() {
		if len(phrase) == 0 {
			return
		}
		enqueue(phraseJob{pcm: phrase})
		sequence++
		phrase = nil
		nextPreview = second
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			// Two missing 100 ms packets also signal a pause on silent WASAPI endpoints.
			if time.Since(lastVoice) >= 200*time.Millisecond {
				flush()
			}
		case packet := <-t.pcm:
			if packet.barrier != nil {
				flush()
				enqueue(phraseJob{barrier: packet.barrier})
				continue
			}
			p := packet.pcm
			if audio.Level(p) > 0.20 {
				lastVoice = time.Now()
				if len(phrase) == 0 {
					phrase = append(phrase, previous...)
					previous = nil
				}
			} else if len(phrase) == 0 {
				previous = p
				continue
			}
			phrase = append(phrase, p...)
			if len(phrase) >= 12*second {
				flush()
				continue
			}
			if len(phrase) >= nextPreview {
				select {
				case slot <- struct{}{}:
					nextPreview = len(phrase) + 2*second
					go func(id int, data []byte) {
						defer func() { <-slot }()
						previewCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
						defer cancel()
						text, err := t.transcribe(previewCtx, data)
						if err == nil {
							select {
							case previews <- previewResult{id, text}:
							case <-ctx.Done():
							}
						}
					}(sequence, bytes.Clone(phrase))
				default:
				}
			}
		}
	}
}

func (t *AITunnel) transcribe(ctx context.Context, pcm []byte) (string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	// bytes.Buffer writes never fail.
	_ = writer.WriteField("model", "nova-3")
	_ = writer.WriteField("language", t.language)
	file, err := writer.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="file"; filename="phrase.wav"`}, "Content-Type": {"audio/wav"}})
	if err != nil {
		return "", err
	}
	size := uint32(len(pcm))
	header := struct {
		RIFF               [4]byte
		Size               uint32
		Format             [8]byte
		FormatSize         uint32
		Encoding, Channels uint16
		Rate, ByteRate     uint32
		Align, Bits        uint16
		Data               [4]byte
		Length             uint32
	}{Size: size + 36, FormatSize: 16, Encoding: 1, Channels: audio.Channels, Rate: audio.SampleRate, ByteRate: audio.SampleRate * audio.BytesPerSample, Align: audio.BytesPerSample, Bits: 16, Length: size}
	copy(header.RIFF[:], "RIFF")
	copy(header.Format[:], "WAVEfmt ")
	copy(header.Data[:], "data")
	if err := binary.Write(file, binary.LittleEndian, header); err != nil {
		return "", err
	}
	if _, err = file.Write(pcm); err != nil {
		return "", err
	}
	if err = writer.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+t.key)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := http.Client{Transport: t.transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("Nova-3: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		if t.transport != nil {
			switch res.StatusCode {
			case 429:
				return "", fmt.Errorf("Voicer: достигнут лимит. Проверьте остаток секунд в настройках")
			case 401, 403:
				return "", fmt.Errorf("Voicer: проверьте токен и срок действия доступа")
			}
		}
		return "", fmt.Errorf("Nova-3: HTTP %d", res.StatusCode)
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result); err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Text), nil
}
