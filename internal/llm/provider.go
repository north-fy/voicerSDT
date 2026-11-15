// Package llm streams answers from language-model providers.
//
// Voicer keeps the provider-specific wire formats behind one interface:
// OpenAI-compatible chat completions, Anthropic Messages and Gemini
// generateContent. The service layer builds the prompt and forwards deltas to
// the overlay.
package llm

import (
	"context"
	"fmt"
)

// Message is one chat message sent to a provider.
type Message struct {
	Role    string
	Content string
}

// Request describes a single answer request.
type Request struct {
	System      string
	Messages    []Message
	MaxTokens   int
	Temperature float64
}

// Delta is one streaming update. Exactly one of Text or Err is set.
type Delta struct {
	Text string
	Err  error
}

// Provider is a streaming language-model backend.
type Provider interface {
	// Name is the provider identifier surfaced in the UI ("openai", ...).
	Name() string
	// Model is the model currently configured.
	Model() string
	// Stream starts a request and returns a channel of deltas. The channel is
	// closed when the answer ends. Configuration errors are returned
	// immediately; network/stream errors are delivered as Delta.Err.
	Stream(ctx context.Context, req Request) (<-chan Delta, error)
}

// Error is a structured LLM failure the UI can present.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

const (
	// CodeKeyMissing means no provider API key is configured.
	CodeKeyMissing = "llm_key_missing"
	// CodeAuthFailed means the provider rejected the API key.
	CodeAuthFailed = "llm_auth_failed"
	// CodeConnectFailed means the request could not reach the provider.
	CodeConnectFailed = "llm_connect_failed"
	// CodeStreamFailed means the stream broke or the provider returned an error.
	CodeStreamFailed = "llm_stream_failed"
	// CodeNoQuestion means there is nothing to answer yet.
	CodeNoQuestion = "llm_no_question"
	// CodeNotConfigured means the provider name or model is invalid.
	CodeNotConfigured = "llm_not_configured"
)
