package stt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	deepgramEndpoint = "wss://api.deepgram.com/v1/listen"
	deepgramModel    = "nova-3"
	// defaultLanguage is Russian: Voicer is tuned for Russian-language
	// interviews. "multi" is available through WithLanguage for mixed speech.
	defaultLanguage = "ru"

	audioQueueSize  = 32 // ~3.2 s of 100 ms chunks
	keepAlivePeriod = 8 * time.Second
	backoffBase     = 500 * time.Millisecond
	backoffMax      = 8 * time.Second
	closeTimeout    = 2 * time.Second
)

// Deepgram is a streaming transcriber backed by Deepgram's /v1/listen
// WebSocket. The connection is supervised: a dropped stream is re-established
// with exponential backoff, and audio queued while offline is discarded so the
// transcript does not fall behind.
type Deepgram struct {
	key      string
	endpoint string
	model    string
	language string

	// dialer, backoffBase and keepAlive are overridable in tests.
	dialer      *websocket.Dialer
	backoffBase time.Duration
	backoffMax  time.Duration
	keepAlive   time.Duration

	audio chan []byte

	mu         sync.Mutex
	started    bool
	closed     bool
	conn       *websocket.Conn
	cancel     context.CancelFunc
	done       chan struct{}
	finishOnce sync.Once

	onEvent  func(Event)
	onStatus func(Status)
}

// Option customizes a Deepgram transcriber.
type Option func(*Deepgram)

// WithEndpoint overrides the WebSocket endpoint. It is used for self-hosted
// Deepgram deployments and for pointing the app at a local test server.
func WithEndpoint(endpoint string) Option {
	return func(d *Deepgram) {
		if trimmed := strings.TrimSpace(endpoint); trimmed != "" {
			d.endpoint = trimmed
		}
	}
}

// WithModel overrides the STT model. Empty keeps the default ("nova-3", which
// Deepgram resolves to the latest nova-3-general release).
func WithModel(model string) Option {
	return func(d *Deepgram) {
		if trimmed := strings.TrimSpace(model); trimmed != "" {
			d.model = trimmed
		}
	}
}

// WithLanguage overrides the recognition language. Empty keeps the default
// ("ru"). Use "multi" for mixed Russian/English speech.
func WithLanguage(language string) Option {
	return func(d *Deepgram) {
		if trimmed := strings.TrimSpace(language); trimmed != "" {
			d.language = trimmed
		}
	}
}

// NewDeepgram returns a transcriber for the given API key. The stream does not
// connect until Start is called.
func NewDeepgram(key string, opts ...Option) *Deepgram {
	d := &Deepgram{
		key:         strings.TrimSpace(key),
		endpoint:    deepgramEndpoint,
		model:       deepgramModel,
		language:    defaultLanguage,
		audio:       make(chan []byte, audioQueueSize),
		backoffBase: backoffBase,
		backoffMax:  backoffMax,
		keepAlive:   keepAlivePeriod,
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

// Start connects to Deepgram and returns once the stream is ready.
func (d *Deepgram) Start(ctx context.Context, onEvent func(Event), onStatus func(Status)) error {
	if d.key == "" {
		return &Error{Code: CodeKeyMissing, Message: "Deepgram API key is not configured (DEEPGRAM_API_KEY)"}
	}

	d.mu.Lock()
	if d.started {
		d.mu.Unlock()
		return &Error{Code: CodeStreamFailed, Message: "transcriber is already started"}
	}
	d.started = true
	d.onEvent = onEvent
	d.onStatus = onStatus
	runCtx, cancel := context.WithCancel(ctx)
	d.cancel = cancel
	d.done = make(chan struct{})
	d.mu.Unlock()

	d.report(Status{State: StatusConnecting, Message: "подключаюсь к Deepgram"})
	conn, err := d.dial(runCtx)
	if err != nil {
		cancel()
		d.finish()
		return err
	}
	d.setConn(conn)
	d.report(Status{State: StatusConnected, Message: "Deepgram подключён"})

	go d.supervise(runCtx, conn)
	go func() {
		select {
		case <-runCtx.Done():
			d.closeCurrentConn()
		case <-d.done:
		}
	}()
	return nil
}

// Write queues one PCM chunk. It never blocks; when the queue is full the
// oldest chunk is dropped.
func (d *Deepgram) Write(pcm []byte) {
	if len(pcm) == 0 {
		return
	}
	d.mu.Lock()
	active := d.started && !d.closed
	d.mu.Unlock()
	if !active {
		return
	}
	data := make([]byte, len(pcm))
	copy(data, pcm)
	select {
	case d.audio <- data:
	default:
		select {
		case <-d.audio:
		default:
		}
		select {
		case d.audio <- data:
		default:
		}
	}
}

// Close stops the stream and releases the connection. Safe to call twice.
func (d *Deepgram) Close() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.closed = true
	cancel := d.cancel
	done := d.done
	d.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	d.closeCurrentConn()
	if done != nil {
		select {
		case <-done:
		case <-time.After(closeTimeout):
			log.Printf("voicer: deepgram did not stop in time")
		}
	}
	d.flushAudio()
	d.report(Status{State: StatusStopped, Message: "транскрипция остановлена"})
}

// supervise reads from the current connection and reconnects with backoff.
func (d *Deepgram) supervise(ctx context.Context, conn *websocket.Conn) {
	defer d.finish()

	backoff := d.backoffBase
	for {
		connDone := make(chan struct{})
		go d.writeLoop(ctx, conn, connDone)

		err := d.readLoop(conn)
		close(connDone)
		_ = conn.Close()
		d.clearConn(conn)

		if ctx.Err() != nil || d.isClosed() {
			return
		}

		log.Printf("voicer: deepgram stream ended: %v", err)
		d.report(Status{State: StatusReconnecting, Message: describeStreamError(err)})

		var next *websocket.Conn
		for {
			if !sleepCtx(ctx, backoff) {
				return
			}
			next, err = d.dial(ctx)
			if err == nil {
				break
			}
			if isAuthError(err) {
				log.Printf("voicer: deepgram reconnect rejected: %v", err)
				d.report(Status{State: StatusUnavailable, Message: err.Error()})
				return
			}
			backoff *= 2
			if backoff > d.backoffMax {
				backoff = d.backoffMax
			}
			log.Printf("voicer: deepgram reconnect failed: %v", err)
			d.report(Status{State: StatusReconnecting, Message: err.Error()})
		}

		backoff = d.backoffBase
		d.setConn(next)
		// Audio captured while offline is stale; start from the live edge.
		d.flushAudio()
		conn = next
		log.Printf("voicer: deepgram reconnected")
		d.report(Status{State: StatusConnected, Message: "Deepgram переподключён"})
	}
}

func (d *Deepgram) readLoop(conn *websocket.Conn) error {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		d.handleMessage(data)
	}
}

func (d *Deepgram) writeLoop(ctx context.Context, conn *websocket.Conn, done <-chan struct{}) {
	ticker := time.NewTicker(d.keepAlive)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
			if err := writeJSON(conn, map[string]string{"type": "KeepAlive"}); err != nil {
				_ = conn.Close()
				return
			}
		case pcm := <-d.audio:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.BinaryMessage, pcm); err != nil {
				log.Printf("voicer: deepgram write: %v", err)
				_ = conn.Close()
				return
			}
		}
	}
}

func writeJSON(conn *websocket.Conn, payload any) error {
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return conn.WriteJSON(payload)
}

func (d *Deepgram) handleMessage(data []byte) {
	var msg deepgramMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		log.Printf("voicer: deepgram: cannot parse message: %v", err)
		return
	}
	if msg.Type == "" && (msg.ErrCode != "" || msg.ErrMsg != "") {
		msg.Type = "Error"
		msg.Description = strings.TrimSpace(msg.ErrCode + ": " + msg.ErrMsg)
	}

	switch msg.Type {
	case "Results":
		alternatives, err := msg.alternatives()
		if err != nil {
			log.Printf("voicer: deepgram: cannot parse results: %v", err)
			return
		}
		if len(alternatives) == 0 {
			return
		}
		text := strings.TrimSpace(alternatives[0].Transcript)
		if text == "" {
			return
		}
		d.event(Event{
			Text:     text,
			Final:    msg.IsFinal,
			Start:    msg.Start,
			Duration: msg.Duration,
		})
	case "Error":
		description := msg.Description
		if description == "" {
			description = msg.Message
		}
		if description == "" {
			description = "Deepgram reported an error"
		}
		log.Printf("voicer: deepgram error: %s", description)
		d.report(Status{State: StatusError, Message: description})
	case "Metadata":
		if msg.RequestID != "" {
			log.Printf("voicer: deepgram request %s", msg.RequestID)
		}
	case "UtteranceEnd":
		// Deepgram ends an utterance by sending channel *indices* (an array),
		// and the final Results message already carries the text. Nothing to do.
	}
}

func (d *Deepgram) dial(ctx context.Context) (*websocket.Conn, error) {
	header := http.Header{}
	header.Set("Authorization", "Token "+d.key)

	dialer := d.dialer
	if dialer == nil {
		dialer = &websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	}
	conn, resp, err := dialer.DialContext(ctx, d.listenURL(), header)
	if err != nil {
		code := CodeConnectFailed
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		switch status {
		case http.StatusUnauthorized, http.StatusForbidden:
			code = CodeAuthFailed
		}
		message := fmt.Sprintf("cannot connect to Deepgram: %v", err)
		if status != 0 {
			message = fmt.Sprintf("Deepgram rejected the connection (HTTP %d)", status)
		}
		return nil, &Error{Code: code, Message: message}
	}
	return conn, nil
}

func (d *Deepgram) listenURL() string {
	u, err := url.Parse(d.endpoint)
	if err != nil {
		return d.endpoint
	}
	q := u.Query()
	q.Set("encoding", "linear16")
	q.Set("sample_rate", "16000")
	q.Set("channels", "1")
	q.Set("model", d.model)
	q.Set("language", d.language)
	q.Set("interim_results", "true")
	q.Set("smart_format", "true")
	q.Set("endpointing", "300")
	q.Set("utterance_end_ms", "1000")
	u.RawQuery = q.Encode()
	return u.String()
}

func (d *Deepgram) setConn(conn *websocket.Conn) {
	d.mu.Lock()
	d.conn = conn
	d.mu.Unlock()
}

func (d *Deepgram) clearConn(conn *websocket.Conn) {
	d.mu.Lock()
	if d.conn == conn {
		d.conn = nil
	}
	d.mu.Unlock()
}

func (d *Deepgram) closeCurrentConn() {
	d.mu.Lock()
	conn := d.conn
	d.conn = nil
	d.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (d *Deepgram) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

func (d *Deepgram) finish() {
	d.finishOnce.Do(func() {
		d.mu.Lock()
		done := d.done
		d.mu.Unlock()
		if done != nil {
			close(done)
		}
	})
}

func (d *Deepgram) flushAudio() {
	for {
		select {
		case <-d.audio:
		default:
			return
		}
	}
}

func (d *Deepgram) event(ev Event) {
	if d.onEvent != nil {
		d.onEvent(ev)
	}
}

func (d *Deepgram) report(status Status) {
	if d.onStatus != nil {
		d.onStatus(status)
	}
}

// describeStreamError turns a WebSocket read error into a UI-friendly message.
func describeStreamError(err error) string {
	if err == nil {
		return "соединение с Deepgram закрыто"
	}
	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		return "Deepgram закрыл соединение"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "таймаут соединения с Deepgram"
	}
	return fmt.Sprintf("связь с Deepgram прервана: %v", err)
}

func isAuthError(err error) bool {
	var sttErr *Error
	return errors.As(err, &sttErr) && sttErr.Code == CodeAuthFailed
}

func sleepCtx(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type deepgramMessage struct {
	Type        string  `json:"type"`
	IsFinal     bool    `json:"is_final"`
	SpeechFinal bool    `json:"speech_final"`
	Start       float64 `json:"start"`
	Duration    float64 `json:"duration"`
	RequestID   string  `json:"request_id"`
	// Channel is decoded lazily: Results carries {"alternatives": [...]}, while
	// UtteranceEnd sends an array of channel indices in the same field.
	Channel     json.RawMessage `json:"channel"`
	Description string          `json:"description"`
	Message     string          `json:"message"`
	ErrCode     string          `json:"err_code"`
	ErrMsg      string          `json:"err_msg"`
}

type deepgramAlternative struct {
	Transcript string `json:"transcript"`
}

// alternatives extracts the transcript alternatives from a Results message.
func (m deepgramMessage) alternatives() ([]deepgramAlternative, error) {
	if len(m.Channel) == 0 {
		return nil, nil
	}
	var channel struct {
		Alternatives []deepgramAlternative `json:"alternatives"`
	}
	if err := json.Unmarshal(m.Channel, &channel); err != nil {
		return nil, err
	}
	return channel.Alternatives, nil
}
