package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/north/voicer/internal/audio"
	"github.com/north/voicer/internal/llm"
	"github.com/north/voicer/internal/stt"
)

// TestMain keeps unit tests away from the real profile and Keychain.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "voicer-settings-*")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("VOICER_CONFIG_DIR", dir); err != nil {
		panic(err)
	}
	if err := os.Setenv("VOICER_KEYCHAIN_DISABLED", "1"); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type fakeTranscriber struct {
	writes int
	closed bool
}

func (f *fakeTranscriber) Start(context.Context, func(stt.Event), func(stt.Status)) error {
	return nil
}

func (f *fakeTranscriber) Write([]byte) { f.writes++ }

func (f *fakeTranscriber) Close() { f.closed = true }

func listeningService() (*AppService, *fakeTranscriber) {
	s := NewAppService()
	fake := &fakeTranscriber{}
	s.listening = true
	s.listenID = 1
	s.transcriber = fake
	return s, fake
}

func TestTranscriptCache(t *testing.T) {
	s, _ := listeningService()

	s.handleTranscriptEvent(1, stt.Event{Text: "  привет  ", Final: false})
	if got := s.Interim(); got != "привет" {
		t.Fatalf("interim = %q, want %q", got, "привет")
	}

	s.handleTranscriptEvent(1, stt.Event{Text: " привет, мир ", Final: true})
	if got := s.Interim(); got != "" {
		t.Fatalf("interim after final = %q, want empty", got)
	}

	entries := s.Transcript()
	if len(entries) != 1 || entries[0].Text != "привет, мир" {
		t.Fatalf("transcript = %+v, want one entry with the final text", entries)
	}
	if entries[0].TS == 0 {
		t.Fatal("final entry has no timestamp")
	}

	// Events from an older listening session are ignored.
	s.handleTranscriptEvent(2, stt.Event{Text: "чужое", Final: true})
	if got := len(s.Transcript()); got != 1 {
		t.Fatalf("stale event changed the transcript: %d entries", got)
	}
}

func TestTranscriptLimit(t *testing.T) {
	s, _ := listeningService()
	for i := 0; i < transcriptLimit+10; i++ {
		s.handleTranscriptEvent(1, stt.Event{Text: fmt.Sprintf("final-%d", i), Final: true})
	}
	entries := s.Transcript()
	if len(entries) != transcriptLimit {
		t.Fatalf("transcript length = %d, want %d", len(entries), transcriptLimit)
	}
	if entries[0].Text != "final-10" {
		t.Fatalf("oldest entry = %q, want final-10", entries[0].Text)
	}
}

func TestHandlePCMFeedsTranscriber(t *testing.T) {
	s, fake := listeningService()
	s.handlePCM(1, make([]byte, 3200), 0.4)
	if fake.writes != 1 {
		t.Fatalf("transcriber writes = %d, want 1", fake.writes)
	}

	// PCM from a stale session must not reach the fresh stream.
	s.handlePCM(2, make([]byte, 3200), 0.4)
	if fake.writes != 1 {
		t.Fatalf("stale PCM reached the transcriber: %d writes", fake.writes)
	}
}

func TestStopListeningClosesTranscriber(t *testing.T) {
	s, fake := listeningService()
	s.interim = "недоговорённое"

	if got := s.StopListening(); got != "idle" {
		t.Fatalf("state after stop = %q, want idle", got)
	}
	if !fake.closed {
		t.Fatal("transcriber was not closed")
	}
	if s.transcriber != nil {
		t.Fatal("transcriber reference was not cleared")
	}
	if got := s.Interim(); got != "" {
		t.Fatalf("interim after stop = %q, want empty", got)
	}
	if got := s.STTStatus(); got.State != "" {
		t.Fatalf("stt state after stop = %q, want empty", got.State)
	}
}

func TestMissingDeepgramKeyIsReported(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "  ")
	s, _ := listeningService()

	s.startTranscription(context.Background(), 1)

	status := s.STTStatus()
	if status.State != stt.StatusUnavailable {
		t.Fatalf("stt state = %q, want %q", status.State, stt.StatusUnavailable)
	}
	last := s.LastError()
	if last == nil || last.Code != stt.CodeKeyMissing {
		t.Fatalf("last error = %+v, want code %q", last, stt.CodeKeyMissing)
	}
	if last.Action != "deepgram_key" {
		t.Fatalf("action = %q, want deepgram_key", last.Action)
	}
	// Capture must remain active: the level meter still works without STT.
	if !s.CaptureActive() {
		t.Fatal("capture stopped because the STT key is missing")
	}
}

func TestSTTStartErrorIsReported(t *testing.T) {
	s, _ := listeningService()
	s.handleSTTStartError(1, &stt.Error{Code: stt.CodeAuthFailed, Message: "bad key"})

	last := s.LastError()
	if last == nil || last.Code != stt.CodeAuthFailed || last.Action != "deepgram_key" {
		t.Fatalf("last error = %+v, want auth failure with key action", last)
	}
	if got := s.STTStatus().State; got != stt.StatusUnavailable {
		t.Fatalf("stt state = %q, want %q", got, stt.StatusUnavailable)
	}

	// Errors from an old session are ignored.
	s.handleSTTStartError(2, &stt.Error{Code: stt.CodeConnectFailed, Message: "late"})
	if got := s.LastError().Code; got != stt.CodeAuthFailed {
		t.Fatalf("stale error replaced the last error: %q", got)
	}
}

func clearLLMEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"VOICER_LLM_PROVIDER", "VOICER_LLM_MODEL", "VOICER_LLM_BASE_URL",
		"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY",
	} {
		t.Setenv(name, "")
	}
}

func TestAskWithoutKeyReportsError(t *testing.T) {
	clearLLMEnv(t)
	s := NewAppService()

	s.Ask(AskInput{Question: "Расскажи про горутины"})

	last := s.LastError()
	if last == nil || last.Code != llm.CodeKeyMissing {
		t.Fatalf("last error = %+v, want %q", last, llm.CodeKeyMissing)
	}
	if last.Action != "llm_key" {
		t.Fatalf("action = %q, want llm_key", last.Action)
	}
	if s.State() != "idle" {
		t.Fatalf("state = %q, want idle", s.State())
	}
}

func TestAskWithoutQuestionReportsError(t *testing.T) {
	clearLLMEnv(t)
	t.Setenv("OPENAI_API_KEY", "test-key")
	s := NewAppService()

	s.Ask(AskInput{})

	last := s.LastError()
	if last == nil || last.Code != llm.CodeNoQuestion {
		t.Fatalf("last error = %+v, want %q", last, llm.CodeNoQuestion)
	}
}

func TestAskStreamsAnswerFromFakeProvider(t *testing.T) {
	clearLLMEnv(t)
	t.Setenv("VOICER_LLM_PROVIDER", "openai")
	t.Setenv("OPENAI_API_KEY", "test-key")
	t.Setenv("VOICER_LLM_MODEL", "test-model")

	type request struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Stream bool `json:"stream"`
	}
	requests := make(chan request, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body request
		_ = json.NewDecoder(r.Body).Decode(&body)
		requests <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Горутины — \"}}]}\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"легковесные потоки.\"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("VOICER_LLM_BASE_URL", srv.URL)

	s := NewAppService()
	s.listening = true
	s.listenID = 1
	s.transcript = []FinalPayload{
		{Text: "НЕ ОТПРАВЛЯТЬ"},
		{Text: "Контекст Go"},
		{Text: "Расскажи про горутины"},
		{Text: "И чем они отличаются от потоков?"},
	}

	s.Ask(AskInput{Topic: "Go backend", Skills: "Go, gRPC", Prompt: "Без воды"})

	select {
	case body := <-requests:
		if body.Model != "test-model" || !body.Stream {
			t.Fatalf("request = %+v", body)
		}
		if len(body.Messages) != 2 {
			t.Fatalf("messages = %+v, want system + user", body.Messages)
		}
		if !strings.Contains(body.Messages[0].Content, "Go backend") ||
			!strings.Contains(body.Messages[0].Content, "Go, gRPC") ||
			!strings.Contains(body.Messages[0].Content, "Без воды") {
			t.Fatalf("system prompt is missing context:\n%s", body.Messages[0].Content)
		}
		user := body.Messages[1].Content
		if strings.Contains(user, "НЕ ОТПРАВЛЯТЬ") || !strings.Contains(user, "Контекст Go") || !strings.Contains(user, "последний содержательный вопрос") {
			t.Fatalf("incorrect transcript context: %s", user)
		}
		if !strings.Contains(user, "Расскажи про горутины") || !strings.Contains(user, "И чем они отличаются от потоков?") {
			t.Fatalf("user prompt is missing transcript turns:\n%s", user)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not receive a request")
	}

	deadline := time.Now().Add(5 * time.Second)
	for s.State() == "answering" {
		if time.Now().After(deadline) {
			t.Fatalf("answer did not finish; state = %q", s.State())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAskUsesInterimWhenTranscriptEmpty(t *testing.T) {
	clearLLMEnv(t)
	t.Setenv("OPENAI_API_KEY", "test-key")
	t.Setenv("VOICER_LLM_PROVIDER", "openai")
	t.Setenv("VOICER_LLM_BASE_URL", "http://127.0.0.1:1")

	s := NewAppService()
	s.listening = true
	s.listenID = 1
	s.interim = "что такое контекст в Go?"

	s.Ask(AskInput{})

	// The request fails to connect, but the interim was accepted as a question:
	// the error must be a connection failure, not "no question".
	time.Sleep(100 * time.Millisecond)
	last := s.LastError()
	if last == nil || last.Code == llm.CodeNoQuestion {
		t.Fatalf("last error = %+v, want a stream/connect error", last)
	}
}

type sessionSource struct{ err error }

func (f sessionSource) Start(context.Context, func([]byte, float64)) error { return f.err }
func (sessionSource) Stop()                                                {}
func (sessionSource) Devices() ([]audio.Device, error)                     { return nil, nil }

func TestSessionBoundary(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "")
	s, _, _ := newConfigService(t)
	s.transcript = []FinalPayload{{Text: "old"}}
	s.interim = "partial"
	s.source = sessionSource{err: context.Canceled}
	s.StartListening()
	if len(s.Transcript()) != 1 {
		t.Fatal("failed start erased previous conversation")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.cancelAnswer = cancel
	s.answering = true
	s.source = sessionSource{}
	s.StartListening()
	defer s.StopListening()
	if len(s.Transcript()) != 0 || s.Interim() != "" || s.answering || ctx.Err() == nil {
		t.Fatal("previous conversation survived restart")
	}
	s.transcript = []FinalPayload{{Text: "new"}}
	s.StartListening()
	s.StopListening()
	if len(s.Transcript()) != 1 {
		t.Fatal("duplicate start or stop erased current conversation")
	}
}
