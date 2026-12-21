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

// OpenAI speaks the OpenAI chat-completions protocol, which is also served by
// OpenRouter, DeepSeek, vLLM and other compatible gateways.
type OpenAI struct {
	key     string
	baseURL string
	model   string
	client  *http.Client
}

// NewOpenAI returns an OpenAI-compatible provider.
func NewOpenAI(key, baseURL, model string) *OpenAI {
	return &OpenAI{
		key:     strings.TrimSpace(key),
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		model:   strings.TrimSpace(model),
		client:  newHTTPClient(),
	}
}

func NewCloud(token, url, model string, transport http.RoundTripper) *OpenAI {
	o := NewOpenAI(token, url, model)
	o.client.Transport = transport
	o.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return o
}

func (o *OpenAI) Name() string  { return "openai" }
func (o *OpenAI) Model() string { return o.model }

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIRequest struct {
	Model       string          `json:"model"`
	Messages    []openAIMessage `json:"messages"`
	Stream      bool            `json:"stream"`
	MaxTokens   int             `json:"max_tokens,omitempty"`
	Temperature float64         `json:"temperature,omitempty"`
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Stream implements Provider.
func (o *OpenAI) Stream(ctx context.Context, req Request) (<-chan Delta, error) {
	if o.key == "" {
		return nil, &Error{Code: CodeKeyMissing, Message: "OPENAI_API_KEY is not configured"}
	}

	messages := make([]openAIMessage, 0, len(req.Messages)+1)
	if strings.TrimSpace(req.System) != "" {
		messages = append(messages, openAIMessage{Role: "system", Content: req.System})
	}
	for _, msg := range req.Messages {
		messages = append(messages, openAIMessage(msg))
	}

	body, err := json.Marshal(openAIRequest{
		Model:       o.model,
		Messages:    messages,
		Stream:      true,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	})
	if err != nil {
		return nil, &Error{Code: CodeNotConfigured, Message: err.Error()}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, &Error{Code: CodeNotConfigured, Message: err.Error()}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Authorization", "Bearer "+o.key)

	resp, err := o.client.Do(httpReq)
	if err != nil {
		return nil, wrapTransportError("OpenAI", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		return nil, statusError("OpenAI", resp)
	}

	out := make(chan Delta, 8)
	go func() {
		defer close(out)
		defer func() { _ = resp.Body.Close() }()

		err := readSSE(resp.Body, func(event sseEvent) error {
			data := strings.TrimSpace(event.Data)
			if data == "" {
				return nil
			}
			if data == "[DONE]" {
				return io.EOF
			}
			var chunk openAIStreamChunk
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				return fmt.Errorf("cannot parse OpenAI stream event: %w", err)
			}
			if chunk.Error != nil && chunk.Error.Message != "" {
				return fmt.Errorf("OpenAI stream error: %s", chunk.Error.Message)
			}
			for _, choice := range chunk.Choices {
				if choice.Delta.Content != "" && !sendDelta(ctx, out, Delta{Text: choice.Delta.Content}) {
					return io.EOF
				}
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
