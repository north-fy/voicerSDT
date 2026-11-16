package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func collect(t *testing.T, ch <-chan Delta) (string, error) {
	t.Helper()
	var b strings.Builder
	var streamErr error
	for delta := range ch {
		if delta.Err != nil {
			streamErr = delta.Err
			continue
		}
		b.WriteString(delta.Text)
	}
	return b.String(), streamErr
}

func writeSSE(w http.ResponseWriter, event, data string) {
	if event != "" {
		_, _ = fmt.Fprintf(w, "event: %s\n", event)
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func TestOpenAIStreamsDeltas(t *testing.T) {
	var body openAIRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, "", `{"choices":[{"delta":{"role":"assistant"}}]}`)
		writeSSE(w, "", `{"choices":[{"delta":{"content":"Привет, "}}]}`)
		writeSSE(w, "", `{"choices":[{"delta":{"content":"мир"}}]}`)
		writeSSE(w, "", `[DONE]`)
	}))
	defer srv.Close()

	provider := NewOpenAI("test-key", srv.URL+"/v1", "test-model")
	deltas, err := provider.Stream(context.Background(), Request{
		System: "system prompt",
		Messages: []Message{
			{Role: "user", Content: "вопрос"},
		},
		MaxTokens:   100,
		Temperature: 0.3,
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	text, streamErr := collect(t, deltas)
	if streamErr != nil {
		t.Fatalf("stream error: %v", streamErr)
	}
	if text != "Привет, мир" {
		t.Fatalf("text = %q, want %q", text, "Привет, мир")
	}
	if !body.Stream || body.Model != "test-model" || body.MaxTokens != 100 || body.Temperature != 0.3 {
		t.Fatalf("request = %+v", body)
	}
	if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Content != "вопрос" {
		t.Fatalf("messages = %+v", body.Messages)
	}
}

func TestOpenAIAuthFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"error":{"message":"invalid api key"}}`)
	}))
	defer srv.Close()

	provider := NewOpenAI("bad-key", srv.URL, "test-model")
	_, err := provider.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("Stream returned nil error")
	}
	llmErr, ok := err.(*Error)
	if !ok || llmErr.Code != CodeAuthFailed {
		t.Fatalf("err = %#v, want code %q", err, CodeAuthFailed)
	}
	if !strings.Contains(llmErr.Message, "invalid api key") {
		t.Fatalf("message = %q, want provider detail", llmErr.Message)
	}
}

func TestAnthropicStreamsDeltas(t *testing.T) {
	var body anthropicRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q, want /v1/messages", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "test-key" {
			t.Errorf("x-api-key = %q", got)
		}
		if got := r.Header.Get("anthropic-version"); got == "" {
			t.Error("anthropic-version header is missing")
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, "message_start", `{"type":"message_start"}`)
		writeSSE(w, "content_block_delta", `{"type":"content_block_delta","delta":{"type":"text_delta","text":"Ответ "}}`)
		writeSSE(w, "content_block_delta", `{"type":"content_block_delta","delta":{"type":"text_delta","text":"готов"}}`)
		writeSSE(w, "message_stop", `{"type":"message_stop"}`)
	}))
	defer srv.Close()

	provider := NewAnthropic("test-key", srv.URL, "claude-test")
	deltas, err := provider.Stream(context.Background(), Request{
		System:      "system prompt",
		Messages:    []Message{{Role: "user", Content: "вопрос"}},
		MaxTokens:   400,
		Temperature: 0.4,
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	text, streamErr := collect(t, deltas)
	if streamErr != nil {
		t.Fatalf("stream error: %v", streamErr)
	}
	if text != "Ответ готов" {
		t.Fatalf("text = %q, want %q", text, "Ответ готов")
	}
	if body.System != "system prompt" || len(body.Messages) != 1 || !body.Stream {
		t.Fatalf("request = %+v", body)
	}
}

func TestAnthropicStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, "error", `{"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`)
	}))
	defer srv.Close()

	provider := NewAnthropic("test-key", srv.URL, "claude-test")
	deltas, err := provider.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	_, streamErr := collect(t, deltas)
	if streamErr == nil {
		t.Fatal("stream error is nil")
	}
	llmErr, ok := streamErr.(*Error)
	if !ok || llmErr.Code != CodeStreamFailed || !strings.Contains(llmErr.Message, "overloaded") {
		t.Fatalf("stream error = %#v", streamErr)
	}
}

func TestGeminiStreamsDeltas(t *testing.T) {
	var body geminiRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-test:streamGenerateContent" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("alt"); got != "sse" {
			t.Errorf("alt = %q, want sse", got)
		}
		if got := r.Header.Get("x-goog-api-key"); got != "test-key" {
			t.Errorf("x-goog-api-key = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, "", `{"candidates":[{"content":{"parts":[{"text":"Привет"}]}}]}`)
		writeSSE(w, "", `{"candidates":[{"content":{"parts":[{"text":", мир"}]},"finishReason":"STOP"}]}`)
	}))
	defer srv.Close()

	provider := NewGemini("test-key", srv.URL+"/v1beta", "gemini-test")
	deltas, err := provider.Stream(context.Background(), Request{
		System:      "system prompt",
		Messages:    []Message{{Role: "user", Content: "вопрос"}},
		MaxTokens:   200,
		Temperature: 0.4,
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	text, streamErr := collect(t, deltas)
	if streamErr != nil {
		t.Fatalf("stream error: %v", streamErr)
	}
	if text != "Привет, мир" {
		t.Fatalf("text = %q, want %q", text, "Привет, мир")
	}
	if body.SystemInstruction == nil || body.SystemInstruction.Parts[0].Text != "system prompt" {
		t.Fatalf("system instruction = %+v", body.SystemInstruction)
	}
	if len(body.Contents) != 1 || body.Contents[0].Parts[0].Text != "вопрос" {
		t.Fatalf("contents = %+v", body.Contents)
	}
}

func TestGeminiDisablesThinkingForFlash(t *testing.T) {
	var body geminiRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, "", `{"candidates":[{"content":{"parts":[{"text":"Ответ"}]},"finishReason":"STOP"}]}`)
	}))
	defer srv.Close()

	provider := NewGemini("test-key", srv.URL, "gemini-3.5-flash")
	deltas, err := provider.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "вопрос"}}})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if _, streamErr := collect(t, deltas); streamErr != nil {
		t.Fatalf("stream error: %v", streamErr)
	}
	if body.GenerationConfig.ThinkingConfig == nil || body.GenerationConfig.ThinkingConfig.ThinkingBudget != 0 {
		t.Fatalf("thinking config = %+v, want budget 0", body.GenerationConfig.ThinkingConfig)
	}
}

func TestGeminiKeepsThinkingForPro(t *testing.T) {
	var body geminiRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, "", `{"candidates":[{"content":{"parts":[{"text":"Ответ"}]},"finishReason":"STOP"}]}`)
	}))
	defer srv.Close()

	provider := NewGemini("test-key", srv.URL, "gemini-2.5-pro")
	deltas, err := provider.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "вопрос"}}})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if _, streamErr := collect(t, deltas); streamErr != nil {
		t.Fatalf("stream error: %v", streamErr)
	}
	if body.GenerationConfig.ThinkingConfig != nil {
		t.Fatalf("thinking config = %+v, want nil for pro", body.GenerationConfig.ThinkingConfig)
	}
}

func TestGeminiSkipsThoughtParts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, "", `{"candidates":[{"content":{"parts":[{"text":"внутренние рассуждения","thought":true},{"text":"Ответ"}]}}]}`)
		writeSSE(w, "", `{"candidates":[{"content":{"parts":[{"text":" готов"}]},"finishReason":"STOP"}]}`)
	}))
	defer srv.Close()

	provider := NewGemini("test-key", srv.URL, "gemini-3.5-flash")
	deltas, err := provider.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "вопрос"}}})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	text, streamErr := collect(t, deltas)
	if streamErr != nil {
		t.Fatalf("stream error: %v", streamErr)
	}
	if text != "Ответ готов" {
		t.Fatalf("text = %q, want %q", text, "Ответ готов")
	}
}

func TestProviderMissingKey(t *testing.T) {
	cases := []Provider{
		NewOpenAI("", "http://127.0.0.1:1", "m"),
		NewAnthropic("", "http://127.0.0.1:1", "m"),
		NewGemini("", "http://127.0.0.1:1", "m"),
	}
	for _, provider := range cases {
		_, err := provider.Stream(context.Background(), Request{})
		if err == nil {
			t.Fatalf("%s: Stream returned nil error", provider.Name())
		}
		llmErr, ok := err.(*Error)
		if !ok || llmErr.Code != CodeKeyMissing {
			t.Fatalf("%s: err = %#v, want %q", provider.Name(), err, CodeKeyMissing)
		}
	}
}
