package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/north/voicer/internal/audio"
	"github.com/north/voicer/internal/llm"
	"github.com/north/voicer/internal/prompt"
	"github.com/north/voicer/internal/secrets"
	"github.com/north/voicer/internal/settings"
	"github.com/north/voicer/internal/stt"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ErrorPayload is emitted to the UI when an operation fails in a way the user
// can fix (permission, missing helper, capture start, missing API key).
type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Action names the UI affordance: "screen_recording" shows permission help,
	// "deepgram_key" explains how to provide the STT key, "llm_key" the LLM key.
	Action string `json:"action,omitempty"`
}

// PartialPayload carries the in-flight interim transcript.
type PartialPayload struct {
	Text string `json:"text"`
}

// FinalPayload is one finished utterance.
type FinalPayload struct {
	Text string `json:"text"`
	TS   int64  `json:"ts"`
}

// STTStatusPayload describes the transcription connection state.
type STTStatusPayload struct {
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

// AskInput carries the candidate profile and an optional manual question.
// Empty profile fields fall back to the persisted settings.
type AskInput struct {
	Topic    string `json:"topic,omitempty"`
	Skills   string `json:"skills,omitempty"`
	Prompt   string `json:"prompt,omitempty"`
	Language string `json:"language,omitempty"`
	Style    string `json:"style,omitempty"`
	Question string `json:"question,omitempty"`
}

// LLMStatusPayload describes the configured answer provider.
type LLMStatusPayload struct {
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	KeyPresent bool   `json:"keyPresent"`
	Message    string `json:"message,omitempty"`
}

const (
	// transcriptLimit caps the utterances kept in memory for answer building.
	transcriptLimit = 50
	// answerTranscriptTurns is the transcript tail sent to the model.
	answerTranscriptTurns = 3
	answerMaxTokens       = 500
	answerTemperature     = 0.4
)

// AppService is the bridge between the overlay UI and the Go backend.
// It owns the capture session, the Deepgram stream, the transcript cache and
// the streaming LLM answer.
type AppService struct {
	mu        sync.Mutex
	accountMu sync.Mutex

	documents     []prompt.Document
	settingsStore *settings.Store
	settings      settings.Settings
	secrets       secrets.Store
	listening     bool
	listenID      int
	cancelListen  context.CancelFunc
	source        audio.Source
	level         float64
	lastLevelAt   time.Time
	gotAudio      bool
	lastError     *ErrorPayload

	transcriber stt.Transcriber
	transcript  []FinalPayload
	interim     string
	sttState    string
	sttMessage  string

	answering    bool
	answerID     int
	cancelAnswer context.CancelFunc
}

// NewAppService loads persisted settings and opens the Keychain-backed secret
// store. A missing or unreadable settings file falls back to defaults.
func NewAppService() *AppService {
	store, err := settings.NewStore()
	if err != nil {
		log.Printf("voicer: settings directory: %v", err)
		store = settings.NewStoreAt(filepath.Join(os.TempDir(), "voicer"))
	}
	if cloudURL != "" {
		return newAppService(store, secrets.NewKeychain())
	}
	return newAppService(store, secrets.NewStoreFromEnv())
}

func newAppService(store *settings.Store, keys secrets.Store) *AppService {
	s := &AppService{settingsStore: store, secrets: keys}
	cfg, err := store.Load()
	if err != nil {
		log.Printf("voicer: settings: %v", err)
	}
	s.settings = cfg
	log.Printf("voicer: settings loaded from %s (presets=%d provider=%q)",
		store.Path(), len(cfg.Presets), cfg.LLM.Provider)
	return s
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
	if cloudURL != "" {
		s.accountMu.Lock()
		defer s.accountMu.Unlock()
		a := s.Account()
		if a.ID == "" || a.Seconds <= 0 {
			msg := a.Message
			if msg == "" {
				msg = "Войдите в Voicer и проверьте остаток секунд в настройках."
			}
			s.emitError(ErrorPayload{Code: "cloud_access", Message: msg})
			return s.State()
		}
	}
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

	s.transcript = nil
	if s.cancelAnswer != nil {
		s.cancelAnswer()
	}
	s.answerID++
	s.answering = false
	s.cancelAnswer = nil
	s.listening = true
	s.cancelListen = cancel
	s.level = 0
	s.gotAudio = false
	s.lastError = nil
	s.lastLevelAt = time.Time{}
	s.interim = ""
	s.sttState = ""
	s.sttMessage = ""
	s.mu.Unlock()

	emit("session:started", id)
	log.Printf("voicer: listening started")
	s.emitState()
	s.emitLevel(0)
	// Transcription runs alongside capture: a missing or failing key must not
	// stop the audio meter from working.
	s.startTranscription(ctx, id)
	return "listening"
}

// StopListening stops capture and resets the level meter.
func (s *AppService) StopListening() string {
	s.mu.Lock()
	s.listenID++
	wasListening := s.listening
	cancel := s.cancelListen
	source := s.source
	transcriber := s.transcriber
	hadInterim := s.interim != ""
	s.transcriber = nil
	s.cancelListen = nil
	s.listening = false
	s.level = 0
	s.interim = ""
	s.sttState = ""
	s.sttMessage = ""
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if source != nil && wasListening {
		source.Stop()
	}
	if transcriber != nil {
		transcriber.Close()
	}
	if wasListening {
		log.Printf("voicer: listening stopped")
		s.emitLevel(0)
		if hadInterim {
			emit("transcript:partial", PartialPayload{})
		}
		emit("stt:status", STTStatusPayload{State: stt.StatusStopped, Message: "транскрипция остановлена"})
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
	transcriber := s.transcriber
	s.mu.Unlock()

	if emit {
		s.emitLevel(smoothed)
	}
	// Write never blocks: if the STT stream is reconnecting, stale audio is
	// dropped instead of delaying capture.
	if transcriber != nil {
		transcriber.Write(pcm)
	}
}

// startTranscription connects the Deepgram stream when a key is available.
// It runs in the background so a slow network does not delay the overlay.
func (s *AppService) startTranscription(ctx context.Context, id int) {
	key, source := s.deepgramKey()
	if key == "" {
		payload := ErrorPayload{
			Code:    stt.CodeKeyMissing,
			Message: "Ключ Deepgram не задан: добавь его в настройках Voicer. Транскрипция выключена, захват звука работает.",
			Action:  "deepgram_key",
		}
		log.Printf("voicer: transcription disabled: %s", payload.Message)
		s.setSTTStatus(stt.StatusUnavailable, payload.Message)
		s.emitError(payload)
		return
	}
	if source != "" {
		log.Printf("voicer: stt key source=%s", source)
	}

	var recorder stt.Transcriber
	if cloudURL != "" {
		recorder = stt.NewCloud(key, cloudURL+"/v1/transcribe", s.cloudTransport())
	} else if os.Getenv("VOICER_STT_PROVIDER") == "aitunnel" {
		recorder = stt.NewAITunnel(key, envOr("VOICER_STT_LANGUAGE", "ru"))
	} else {
		recorder = stt.NewDeepgram(key,
			stt.WithEndpoint(os.Getenv("VOICER_DEEPGRAM_URL")),
			stt.WithLanguage(os.Getenv("VOICER_STT_LANGUAGE")),
			stt.WithModel(os.Getenv("VOICER_STT_MODEL")),
		)
	}
	log.Printf("voicer: stt language=%q model=%q",
		envOr("VOICER_STT_LANGUAGE", "ru"), envOr("VOICER_STT_MODEL", "nova-3"))
	go func() {
		err := recorder.Start(ctx,
			func(ev stt.Event) { s.handleTranscriptEvent(id, ev) },
			func(status stt.Status) { s.handleSTTStatus(id, status) },
		)
		if err != nil {
			s.handleSTTStartError(id, err)
			return
		}

		s.mu.Lock()
		stale := s.listenID != id || !s.listening
		if !stale {
			s.transcriber = recorder
		}
		s.mu.Unlock()
		if stale {
			recorder.Close()
		}
	}()
}

// handleTranscriptEvent updates the transcript cache and notifies the UI.
func (s *AppService) handleTranscriptEvent(id int, ev stt.Event) {
	text := strings.TrimSpace(ev.Text)

	s.mu.Lock()
	if s.listenID != id || !s.listening {
		s.mu.Unlock()
		return
	}

	if !ev.Final {
		if text == s.interim {
			s.mu.Unlock()
			return
		}
		s.interim = text
		s.mu.Unlock()
		emit("transcript:partial", PartialPayload{Text: text})
		return
	}

	s.interim = ""
	entry := FinalPayload{Text: text, TS: time.Now().UnixMilli()}
	if text != "" {
		s.transcript = append(s.transcript, entry)
		if len(s.transcript) > transcriptLimit {
			s.transcript = s.transcript[len(s.transcript)-transcriptLimit:]
		}
	}
	s.mu.Unlock()

	if text == "" {
		// An empty final only closes the interim line.
		emit("transcript:partial", PartialPayload{})
		return
	}
	log.Printf("voicer: transcript received (%d bytes)", len(text))
	emit("transcript:final", entry)
	emit("transcript:partial", PartialPayload{})
}

func (s *AppService) handleSTTStatus(id int, status stt.Status) {
	s.mu.Lock()
	if s.listenID != id || !s.listening {
		s.mu.Unlock()
		return
	}
	s.sttState = status.State
	s.sttMessage = status.Message
	s.mu.Unlock()
	if status.State != stt.StatusReconnecting {
		log.Printf("voicer: stt %s: %s", status.State, status.Message)
	}
	emit("stt:status", STTStatusPayload{State: status.State, Message: status.Message})
}

func (s *AppService) handleSTTStartError(id int, err error) {
	s.mu.Lock()
	active := s.listenID == id && s.listening
	s.mu.Unlock()
	if !active {
		return
	}

	payload := ErrorPayload{Code: stt.CodeConnectFailed, Message: err.Error()}
	var sttErr *stt.Error
	if errors.As(err, &sttErr) {
		payload.Code = sttErr.Code
		payload.Message = sttErr.Message
	}
	if payload.Code == stt.CodeAuthFailed || payload.Code == stt.CodeKeyMissing {
		payload.Action = "deepgram_key"
	}
	log.Printf("voicer: transcription failed: %s: %s", payload.Code, payload.Message)
	s.setSTTStatus(stt.StatusUnavailable, payload.Message)

	// Audio capture keeps running; only transcription is unavailable.
	s.mu.Lock()
	stored := payload
	s.lastError = &stored
	s.mu.Unlock()
	emit("error", payload)
}

func (s *AppService) setSTTStatus(state, message string) {
	s.mu.Lock()
	s.sttState = state
	s.sttMessage = message
	s.mu.Unlock()
	emit("stt:status", STTStatusPayload{State: state, Message: message})
}

// Transcript returns the finalized utterances seen so far.
func (s *AppService) Transcript() []FinalPayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]FinalPayload, len(s.transcript))
	copy(out, s.transcript)
	return out
}

// Interim returns the current in-flight (non-final) transcript.
func (s *AppService) Interim() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.interim
}

// STTStatus returns the current transcription state so the UI can bootstrap
// without waiting for the next status event.
func (s *AppService) STTStatus() STTStatusPayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	return STTStatusPayload{State: s.sttState, Message: s.sttMessage}
}

// DeepgramKeyPresent reports whether a Deepgram key is available from the
// Keychain or the environment.
func (s *AppService) DeepgramKeyPresent() bool {
	key, _ := s.deepgramKey()
	return key != ""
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

// Ask streams an answer to the latest interview question. A new call cancels
// the previous one. The question is taken from input.Question, then the
// in-flight transcript, then the last finished utterance.
func (s *AppService) Ask(input AskInput) {
	question := strings.TrimSpace(input.Question)
	s.mu.Lock()
	docs := s.documents
	if s.cancelAnswer != nil {
		s.cancelAnswer()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.answerID++
	id := s.answerID
	s.cancelAnswer = cancel
	s.answering = true
	pending, canFlush := s.transcriber.(interface{ Flush(context.Context) error })
	s.mu.Unlock()
	// Only typed questions need an extra line; transcript events already rendered speech.
	emit("answer:start", question)
	emit("state", "answering")
	prepare := func() {
		if canFlush && question == "" {
			wait, stop := context.WithTimeout(ctx, 25*time.Second)
			err := pending.Flush(wait)
			stop()
			if err != nil {
				if s.isCurrentAnswer(id) && ctx.Err() == nil {
					s.emitLLMError(fmt.Errorf("не удалось получить последнюю реплику: %w", err))
				}
				s.finishAnswer(id, "")
				return
			}
		}
		if !s.isCurrentAnswer(id) || ctx.Err() != nil {
			s.finishAnswer(id, "")
			return
		}
		s.mu.Lock()
		start := len(s.transcript) - answerTranscriptTurns
		if start < 0 {
			start = 0
		}
		turns := make([]string, 0, answerTranscriptTurns+1)
		for _, entry := range s.transcript[start:] {
			if text := strings.TrimSpace(entry.Text); text != "" {
				turns = append(turns, text)
			}
		}
		interim := strings.TrimSpace(s.interim)
		s.mu.Unlock()

		if interim != "" && (!canFlush || question != "") {
			turns = append(turns, interim)
		}
		if len(turns) > answerTranscriptTurns {
			turns = turns[len(turns)-answerTranscriptTurns:]
		}
		if question != "" {
			turns = append(turns, question)
		}
		if len(turns) == 0 && len(docs) > 0 {
			turns = append(turns, "Проанализируй приложенные файлы и кратко изложи главное по каждому.")
		}
		if len(turns) == 0 {
			s.emitLLMError(&llm.Error{
				Code:    llm.CodeNoQuestion,
				Message: "Пока нет вопроса: включи «Слушать» или введи вопрос вручную.",
			})
			s.finishAnswer(id, "")
			return
		}

		cfg, err := llm.Resolve(s.llmLookup())
		if err != nil {
			s.emitLLMError(err)
			s.finishAnswer(id, "")
			return
		}
		provider := cfg.NewProvider()
		if cloudURL != "" {
			provider = llm.NewCloud(cfg.APIKey, cloudURL+"/v1", cfg.Model, s.cloudTransport())
		}

		profile := s.currentContext()
		system, user := prompt.Build(prompt.Context{
			Topic:        firstNonEmpty(input.Topic, profile.Topic),
			Skills:       firstNonEmpty(input.Skills, profile.Skills),
			CustomPrompt: firstNonEmpty(input.Prompt, profile.CustomPrompt),
			Language:     firstNonEmpty(input.Language, profile.Language),
			Style:        firstNonEmpty(input.Style, profile.Style),
		}, turns)

		if question != "" {
			user += "\nПриоритет имеет явно введённый запрос в последней строке списка."
		}
		system, user, err = prompt.WithDocuments(system, user, turns[len(turns)-1], docs)
		if err != nil {
			s.emitLLMError(err)
			s.finishAnswer(id, "")
			return
		}
		if !s.isCurrentAnswer(id) || ctx.Err() != nil {
			s.finishAnswer(id, "")
			return
		}
		go func() {
			var answer strings.Builder
			failed := false
			defer func() { s.finishAnswer(id, answer.String()) }()
			deltas, err := provider.Stream(ctx, llm.Request{
				System: system,
				Messages: []llm.Message{
					{Role: "user", Content: user},
				},
				MaxTokens:   answerMaxTokens,
				Temperature: answerTemperature,
			})
			if err != nil {
				if s.isCurrentAnswer(id) {
					s.emitLLMError(err)
				}
				return
			}

			for delta := range deltas {
				if !s.isCurrentAnswer(id) {
					return
				}
				if delta.Err != nil {
					failed = true
					s.emitLLMError(delta.Err)
					break
				}
				if delta.Text == "" {
					continue
				}
				answer.WriteString(delta.Text)
				emit("answer:delta", delta.Text)
			}

			if !failed && answer.Len() == 0 && ctx.Err() == nil {
				s.emitLLMError(&llm.Error{
					Code:    llm.CodeStreamFailed,
					Message: "Провайдер вернул пустой ответ.",
				})
			}
		}()
	}
	if canFlush && question == "" {
		go prepare()
	} else {
		prepare()
	}
}

func (s *AppService) finishAnswer(id int, answer string) {
	s.mu.Lock()
	if s.answerID != id {
		s.mu.Unlock()
		return
	}
	if s.cancelAnswer != nil {
		s.cancelAnswer()
	}
	s.answering = false
	s.cancelAnswer = nil
	s.mu.Unlock()
	if answer != "" {
		log.Printf("voicer: answer ready (%d bytes)", len(answer))
	}
	emit("answer:done", answer)
	s.emitState()
}

func (s *AppService) isCurrentAnswer(id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answerID == id && s.answering
}

// emitLLMError reports a provider failure without stopping audio capture.
func (s *AppService) emitLLMError(err error) {
	payload := ErrorPayload{Code: llm.CodeStreamFailed, Message: err.Error()}
	var llmErr *llm.Error
	if errors.As(err, &llmErr) {
		payload.Code = llmErr.Code
		payload.Message = llmErr.Message
	}
	switch payload.Code {
	case llm.CodeKeyMissing, llm.CodeAuthFailed, llm.CodeNotConfigured:
		if cloudURL == "" {
			payload.Action = "llm_key"
		} else {
			payload.Message = "Проверьте токен Voicer и срок действия доступа."
		}
	}
	log.Printf("voicer: llm failed: %s: %s", payload.Code, payload.Message)
	s.emitError(payload)
}

// LLMStatus reports the resolved provider for the settings UI.
func (s *AppService) LLMStatus() LLMStatusPayload {
	status := llm.CurrentStatus(s.llmLookup())
	return LLMStatusPayload{
		Provider:   status.Provider,
		Model:      status.Model,
		KeyPresent: status.KeyPresent,
		Message:    status.Message,
	}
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
	log.Printf("voicer: capture failed: %s: %s", payload.Code, payload.Message)
	s.emitError(payload)
}

// emitError stores the failure for late-mounting UIs and emits it.
func (s *AppService) emitError(payload ErrorPayload) {
	s.mu.Lock()
	stored := payload
	s.lastError = &stored
	s.mu.Unlock()
	emit("error", payload)
}

// envOr returns the trimmed environment value or fallback when it is empty.
func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

// emit is a nil-safe wrapper around the Wails event bus.
func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}
