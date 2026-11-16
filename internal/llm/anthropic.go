package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Anthropic implements the Messages streaming API.
type Anthropic struct {
	key     string
	baseURL string
	model   string
	client  *http.Client
}

// NewAnthropic returns an Anthropic provider.
func NewAnthropic(key, baseURL, model string) *Anthropic {
	return &Anthropic{
		key:     strings.TrimSpace(key),
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		model:   strings.TrimSpace(model),
		client:  newHTTPClient(),
	}
}

func (a *Anthropic) Name() string  { return "anthropic" }
func (a *Anthropic) Model() string { return a.model }

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	System      string             `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
	MaxTokens   int                `json:"max_tokens"`
	Temperature float64            `json:"temperature,omitempty"`
	Stream      bool               `json:"stream"`
}

type anthropicStreamEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Text string `json:"text"`
	} `json:"delta"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// Stream implements Provider.
func (a *Anthropic) Stream(ctx context.Context, req Request) (<-chan Delta, error) {
	if a.key == "" {
		return nil, &Error{Code: CodeKeyMissing, Message: "ANTHROPIC_API_KEY is not configured"}
	}

	messages := make([]anthropicMessage, 0, len(req.Messages))
	for _, msg := range req.Messages {
		messages = append(messages, anthropicMessage(msg))
	}
	body, err := json.Marshal(anthropicRequest{
		Model:       a.model,
		System:      req.System,
		Messages:    messages,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stream:      true,
	})
	if err != nil {
		return nil, &Error{Code: CodeNotConfigured, Message: err.Error()}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, &Error{Code: CodeNotConfigured, Message: err.Error()}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("x-api-key", a.key)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := a.client.Do(httpReq)
	if err != nil {
		return nil, wrapTransportError("Anthropic", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		return nil, statusError("Anthropic", resp)
	}

	out := make(chan Delta, 8)
	go func() {
		defer close(out)
		defer func() { _ = resp.Body.Close() }()

		err := readSSE(resp.Body, func(event sseEvent) error {
			data := strings.TrimSpace(event.Data)
			if data == "" || data == "[DONE]" {
				return nil
			}
			var payload anthropicStreamEvent
			if err := json.Unmarshal([]byte(data), &payload); err != nil {
				return fmt.Errorf("cannot parse Anthropic stream event: %w", err)
			}
			switch payload.Type {
			case "content_block_delta":
				if payload.Delta.Text != "" && !sendDelta(ctx, out, Delta{Text: payload.Delta.Text}) {
					return io.EOF
				}
			case "message_stop":
				return io.EOF
			case "error":
				message := "Anthropic reported an error"
				if payload.Error != nil && payload.Error.Message != "" {
					message = payload.Error.Message
				}
				return fmt.Errorf("%s", message)
			}
			return nil
		})
		if err == nil || err == io.EOF || ctx.Err() != nil {
			return
		}
		sendDelta(ctx, out, Delta{Err: &Error{Code: CodeStreamFailed, Message: err.Error()}})
	}()
	return out, nil
}
