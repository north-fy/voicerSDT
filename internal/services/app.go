package services

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/north/voicer/internal/audio"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ErrorPayload is emitted to the UI when an operation fails in a way the user
// can fix (permission, missing helper, capture start).
type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Action names the UI affordance: "screen_recording" shows permission help.
	Action string `json:"action,omitempty"`
}

// AppService is the bridge between the overlay UI and the Go backend.
// Step 2 wires real system audio capture and exposes its level to the UI;
// STT and LLM are added in the next steps.
type AppService struct {
	mu sync.Mutex

	listening    bool
	listenID     int
	cancelListen context.CancelFunc
	source       audio.Source
	level        float64
	lastLevelAt  time.Time
	gotAudio     bool
	lastError    *ErrorPayload

	answering    bool
	answerID     int
	cancelAnswer context.CancelFunc
}

func NewAppService() *AppService {
	return &AppService{}
}

// State returns the current session state: idle, listening or answering.
func (s *AppService) State() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked()
}

// CaptureActive reports whether system audio capture is running. It is
// distinct from State: capture keeps running while an answer is streamed.
func (s *AppService) CaptureActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listening
}

func (s *AppService) stateLocked() string {
	switch {
	case s.answering:
		return "answering"
	case s.listening:
		return "listening"
	default:
		return "idle"
	}
}

// StartListening starts macOS system audio capture and blocks until audio is
// flowing or the attempt fails. On failure the UI receives an `error` event.
func (s *AppService) StartListening() string {
	s.mu.Lock()
	if s.listening {
		state := s.stateLocked()
		s.mu.Unlock()
		return state
	}
	s.listenID++
	id := s.listenID
	if s.source == nil {
		s.source = audio.NewSource()
	}
	source := s.source
	s.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	err := source.Start(ctx, func(pcm []byte, level float64) {
		s.handlePCM(id, pcm, level)
	})
	if err != nil {
		cancel()
		s.emitCaptureError(err)
		s.emitState()
		return "idle"
	}

	s.mu.Lock()
	if s.listenID != id {
		// A Stop arrived while the helper was starting.
		s.mu.Unlock()
		cancel()
		source.Stop()
		return "idle"
	}
	s.listening = true
	s.cancelListen = cancel
	s.level = 0
	s.gotAudio = false
	s.lastError = nil
	s.lastLevelAt = time.Time{}
	s.mu.Unlock()

	log.Printf("voicer: listening started")
	s.emitState()
	s.emitLevel(0)
	return "listening"
}

// StopListening stops capture and resets the level meter.
func (s *AppService) StopListening() string {
	s.mu.Lock()
	s.listenID++
	wasListening := s.listening
	cancel := s.cancelListen
	source := s.source
	s.cancelListen = nil
	s.listening = false
	s.level = 0
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if source != nil && wasListening {
		source.Stop()
	}
	if wasListening {
		log.Printf("voicer: listening stopped")
		s.emitLevel(0)
		s.emitState()
	}
	return s.State()
}

// ToggleListening starts or stops capture; used by the hotkey and the button.
func (s *AppService) ToggleListening() string {
	s.mu.Lock()
	listening := s.listening
	s.mu.Unlock()
	if listening {
		return s.StopListening()
	}
	return s.StartListening()
}

func (s *AppService) handlePCM(id int, pcm []byte, level float64) {
	now := time.Now()
	s.mu.Lock()
	if s.listenID != id || !s.listening {
		s.mu.Unlock()
		return
	}
	if !s.gotAudio {
		s.gotAudio = true
		log.Printf("voicer: audio flowing (%d Hz, %d channel, s16le)", audio.SampleRate, audio.Channels)
	}
	if level > s.level {
		// Fast attack so speech shows immediately.
		s.level = level
	} else {
		// Slow release keeps the meter from flickering between syllables.
		s.level = s.level*0.8 + level*0.2
	}
	smoothed := s.level
	emit := s.lastLevelAt.IsZero() || now.Sub(s.lastLevelAt) >= 40*time.Millisecond
	if emit {
		s.lastLevelAt = now
	}
	s.mu.Unlock()

	if emit {
		s.emitLevel(smoothed)
	}
	_ = pcm // STT consumes this in step 3.
}

// ScreenRecordingGranted reports the current Screen Recording permission.
func (s *AppService) ScreenRecordingGranted() bool {
	return audio.CheckScreenRecordingPermission()
}

// LastError returns the most recent capture error, or nil. The UI reads it on
// mount so an error emitted before the webview was ready is not lost.
func (s *AppService) LastError() *ErrorPayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastError
}

// RequestScreenRecordingPermission triggers the macOS permission prompt.
func (s *AppService) RequestScreenRecordingPermission() bool {
	return audio.RequestScreenRecordingPermission()
}

// OpenAudioSettings opens System Settings on the Screen Recording pane.
func (s *AppService) OpenAudioSettings() error {
	return audio.OpenScreenRecordingSettings()
}

// SetExpanded resizes the overlay between the pill and the full panel.
func (s *AppService) SetExpanded(expanded bool) {
	window, ok := application.Get().Window.GetByName("overlay")
	if !ok {
		return
	}
	if expanded {
		window.SetSize(380, 560)
		return
	}
	window.SetSize(380, 64)
}

// Ask streams a stub answer so the UI pipeline can be exercised before the
// LLM integration lands. A new call cancels the previous one.
func (s *AppService) Ask(question string) {
	s.mu.Lock()
	if s.cancelAnswer != nil {
		s.cancelAnswer()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.answerID++
	id := s.answerID
	s.cancelAnswer = cancel
	s.answering = true
	s.mu.Unlock()

	emit("answer:start", question)
	emit("state", "answering")

	go func() {
		defer func() {
			s.mu.Lock()
			// A newer Ask() may have replaced this stream; only the latest
			// request is allowed to clear state and emit answer:done.
			if s.answerID != id {
				s.mu.Unlock()
				return
			}
			s.answering = false
			s.cancelAnswer = nil
			s.mu.Unlock()
			emit("answer:done", "")
			s.emitState()
		}()

		chunks := []string{
			"LLM ещё не подключён. ",
			"Это заглушка пайплайна: хоткей, события и стриминг уже работают. ",
			"На следующем шаге сюда придёт ответ модели с учётом темы, навыков и промпта.",
		}
		for _, chunk := range chunks {
			select {
			case <-ctx.Done():
				return
			case <-time.After(140 * time.Millisecond):
			}
			emit("answer:delta", chunk)
		}
	}()
}

// Cancel stops the current answer stream.
func (s *AppService) Cancel() {
	s.mu.Lock()
	cancel := s.cancelAnswer
	s.cancelAnswer = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Shutdown releases the capture helper and answer stream. Safe to call twice.
func (s *AppService) Shutdown() {
	s.StopListening()
	s.Cancel()
}

func (s *AppService) emitState() {
	emit("state", s.State())
}

func (s *AppService) emitLevel(level float64) {
	emit("audio:level", level)
}

func (s *AppService) emitCaptureError(err error) {
	payload := ErrorPayload{Code: "audio_error", Message: err.Error()}
	var audioErr *audio.Error
	if errors.As(err, &audioErr) {
		payload.Code = audioErr.Code
		payload.Message = audioErr.Message
	}
	if payload.Code == audio.CodePermissionDenied {
		payload.Action = "screen_recording"
	}
	s.mu.Lock()
	s.lastError = &payload
	s.mu.Unlock()
	log.Printf("voicer: capture failed: %s: %s", payload.Code, payload.Message)
	emit("error", payload)
}

// emit is a nil-safe wrapper around the Wails event bus.
func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}
