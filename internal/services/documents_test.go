package services

import (
	"encoding/json"
	"fmt"
	"github.com/north/voicer/internal/prompt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDocumentRequestLifecycle(t *testing.T) {
	clearLLMEnv(t)
	t.Setenv("VOICER_LLM_PROVIDER", "openai")
	t.Setenv("OPENAI_API_KEY", "test-key")
	requests := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
			t.Error("invalid provider request")
			return
		}
		requests <- body.Messages[1].Content
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("VOICER_LLM_BASE_URL", srv.URL)
	s := NewAppService()
	defer s.Cancel()
	if err := s.SetDocuments([]prompt.Document{{Name: "project.txt", Text: "AZURITE-7281"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDocuments(make([]prompt.Document, 6)); err == nil {
		t.Fatal("file count limit ignored")
	}
	for i, input := range []AskInput{{}, {Question: "Назови номер проекта"}, {Question: "Другой вопрос"}} {
		if i == 2 {
			if err := s.SetDocuments(nil); err != nil {
				t.Fatal(err)
			}
		}
		s.Ask(input)
		select {
		case msg := <-requests:
			if strings.Contains(msg, "AZURITE-7281") != (i < 2) || !strings.Contains(msg, input.Question) {
				t.Fatalf("request %d lost question or attachment isolation", i)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("request timeout")
		}
	}
}
