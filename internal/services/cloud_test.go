package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/north/voicer/internal/llm"
	"github.com/north/voicer/internal/prompt"
	"github.com/north/voicer/internal/secrets"
	"github.com/north/voicer/internal/stt"
)

func TestClearSessionBeforeTokenChange(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &AppService{
		transcript: []FinalPayload{{Text: "old transcript"}},
		interim:    "unfinished",
		documents:  []prompt.Document{{Name: "old.txt", Text: "private"}},
		answering:  true, cancelAnswer: cancel, answerID: 7,
	}
	s.clearSession()
	if len(s.transcript) != 0 || s.interim != "" || len(s.documents) != 0 || s.answering || ctx.Err() == nil || s.answerID == 7 {
		t.Fatal("previous session data or answer retained")
	}
}

func TestCloudIsolation(t *testing.T) {
	prev := cloudURL
	defer func() { cloudURL = prev }()
	cloudURL = "https://example.invalid"
	t.Setenv("OPENAI_API_KEY", "local")
	t.Setenv("VOICER_LLM_BASE_URL", "https://other.invalid")
	s := &AppService{secrets: secrets.NewMemory()}
	if _, err := llm.Resolve(s.llmLookup()); err == nil {
		t.Fatal("used local API key")
	}
	if err := s.secrets.Set(tokenName, "test"); err != nil {
		t.Fatal(err)
	}
	cfg, err := llm.Resolve(s.llmLookup())
	if err != nil || cfg.APIKey != "test" || cfg.BaseURL != cloudURL+"/v1" {
		t.Fatal("cloud config override")
	}
	req, _ := http.NewRequest(http.MethodPost, "https://other.invalid/v1/answer", nil)
	if res, err := (cloudTransport{randomHex(32)}).RoundTrip(req); err == nil {
		_ = res.Body.Close()
		t.Fatal("unexpected host accepted")
	}
}

func TestCloudAccountLifecycle(t *testing.T) {
	token := "vc_" + strings.Repeat("a", 64)
	keys := secrets.NewMemory()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		device, err := keys.Get(deviceName)
		if err != nil || len(device) != 64 || r.Header.Get("X-Device-ID") != device ||
			r.Header.Get("Authorization") != "Bearer "+token || r.Method != http.MethodPost {
			t.Error("missing device or token")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/v1/activate":
			_, _ = w.Write([]byte(`{"id":"user","seconds":3600,"answers":100,"expires":2000000000}`))
		case "/v1/me":
			_, _ = w.Write([]byte(`{"id":"user","seconds":3539,"answers":99,"expires":2000000000}`))
		case "/v1/logout":
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	oldURL, oldTransport := cloudURL, http.DefaultTransport
	defer func() { cloudURL, http.DefaultTransport = oldURL, oldTransport }()
	cloudURL, http.DefaultTransport = server.URL, server.Client().Transport

	s := &AppService{secrets: keys}
	if a := s.Account(); !a.Enabled || a.ID != "" {
		t.Fatalf("expected login: %+v", a)
	}
	if a := s.Activate("invalid"); a.Message == "" || a.ID != "" {
		t.Fatal("accepted malformed token")
	}
	if a := s.Activate(token); !a.Enabled || a.ID != "user" || a.Seconds != 3600 || a.Answers != 100 {
		t.Fatalf("activation: %+v", a)
	}
	// Reopen with the same credential store and refresh the server balance.
	reopened := &AppService{secrets: keys}
	if a := reopened.Account(); a.ID != "user" || a.Seconds != 3539 || a.Answers != 99 || a.Expires != 2000000000 {
		t.Fatalf("refresh: %+v", a)
	}
	if a := reopened.Logout(); a.Message != "" || a.ID != "" {
		t.Fatalf("logout: %+v", a)
	}
	if a := reopened.Account(); !a.Enabled || a.ID != "" || a.Message != "" {
		t.Fatalf("still signed in: %+v", a)
	}
}

// Opt in with an isolated token, synthetic mono 16 kHz PCM and a linked cloudURL.
func TestCloudLive(t *testing.T) {
	if cloudURL == "" || os.Getenv("VOICER_TEST_TOKEN_FILE") == "" {
		t.Skip("live cloud test disabled")
	}
	token, err := os.ReadFile(os.Getenv("VOICER_TEST_TOKEN_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := os.ReadFile(os.Getenv("VOICER_TEST_PCM"))
	if err != nil {
		t.Fatal(err)
	}
	s := &AppService{secrets: secrets.NewMemory()}
	if a := s.Activate(string(token)); a.ID == "" {
		t.Fatal(a.Message)
	}
	defer func() {
		if a := s.Logout(); a.Message != "" {
			t.Error(a.Message)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	key, _ := s.deepgramKey()
	rec := stt.NewCloud(key, cloudURL+"/v1/transcribe", s.cloudTransport())
	final := make(chan string, 1)
	if err := rec.Start(ctx, func(e stt.Event) {
		if e.Final {
			final <- e.Text
		}
	}, func(stt.Status) {}); err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	rec.Write(pcm)
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var question string
	select {
	case question = <-final:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if question == "" {
		t.Fatal("empty transcript")
	}
	cfg, err := llm.Resolve(s.llmLookup())
	if err != nil {
		t.Fatal(err)
	}
	provider := llm.NewCloud(cfg.APIKey, cfg.BaseURL, cfg.Model, s.cloudTransport())
	stream, err := provider.Stream(ctx, llm.Request{System: "Ответь только цифрой", Messages: []llm.Message{{Role: "user", Content: question}}})
	if err != nil {
		t.Fatal(err)
	}
	var answer strings.Builder
	for d := range stream {
		if d.Err != nil {
			t.Fatal(d.Err)
		}
		answer.WriteString(d.Text)
	}
	t.Log(question, answer.String())
	if !strings.Contains(answer.String(), "4") {
		t.Fatal("expected 4")
	}
}
