package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Gemini implements Google's generateContent streaming API over REST/SSE.
type Gemini struct {
	key     string
	baseURL string
	model   string
	client  *http.Client
}

// NewGemini returns a Gemini provider.
func NewGemini(key, baseURL, model string) *Gemini {
	return &Gemini{
		key:     strings.TrimSpace(key),
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		model:   strings.TrimSpace(model),
		client:  newHTTPClient(),
	}
}

func (g *Gemini) Name() string  { return "gemini" }
func (g *Gemini) Model() string { return g.model }

type geminiPart struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiThinkingConfig struct {
	ThinkingBudget int `json:"thinkingBudget"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"system_instruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  struct {
		MaxOutputTokens int                   `json:"maxOutputTokens,omitempty"`
		Temperature     float64               `json:"temperature,omitempty"`
		ThinkingConfig  *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
	} `json:"generationConfig"`
}

type geminiStreamChunk struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Stream implements Provider.
func (g *Gemini) Stream(ctx context.Context, req Request) (<-chan Delta, error) {
	if g.key == "" {
		return nil, &Error{Code: CodeKeyMissing, Message: "GEMINI_API_KEY is not configured"}
	}

	contents := make([]geminiContent, 0, len(req.Messages))
	for _, msg := range req.Messages {
		contents = append(contents, geminiContent{
			Role:  msg.Role,
			Parts: []geminiPart{{Text: msg.Content}},
		})
	}
	payload := geminiRequest{Contents: contents}
	if strings.TrimSpace(req.System) != "" {
		payload.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: req.System}}}
	}
	payload.GenerationConfig.MaxOutputTokens = req.MaxTokens
	payload.GenerationConfig.Temperature = req.Temperature
	// Gemini 3.x flash models spend most of the output budget on hidden
	// reasoning, which truncates a short interview answer. Disable thinking
	// for flash/lite models; pro models keep their default budget.
	if isGeminiFastModel(g.model) {
		payload.GenerationConfig.ThinkingConfig = &geminiThinkingConfig{ThinkingBudget: 0}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, &Error{Code: CodeNotConfigured, Message: err.Error()}
	}

	endpoint := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", g.baseURL, url.PathEscape(g.model))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, &Error{Code: CodeNotConfigured, Message: err.Error()}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("x-goog-api-key", g.key)

	resp, err := g.client.Do(httpReq)
	if err != nil {
		return nil, wrapTransportError("Gemini", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		return nil, statusError("Gemini", resp)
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
			var chunk geminiStreamChunk
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				return fmt.Errorf("cannot parse Gemini stream event: %w", err)
			}
			if chunk.Error != nil && chunk.Error.Message != "" {
				return fmt.Errorf("Gemini stream error: %s", chunk.Error.Message)
			}
			if reason := chunk.PromptFeedback.BlockReason; reason != "" {
				return fmt.Errorf("Gemini blocked the prompt (%s)", reason)
			}
			for _, candidate := range chunk.Candidates {
				if candidate.FinishReason == "SAFETY" || candidate.FinishReason == "RECITATION" {
					return fmt.Errorf("Gemini stopped the answer (%s)", candidate.FinishReason)
				}
				for _, part := range candidate.Content.Parts {
					// Thought parts are internal reasoning; never show them
					// to the candidate.
					if part.Thought || part.Text == "" {
						continue
					}
					if !sendDelta(ctx, out, Delta{Text: part.Text}) {
						return io.EOF
					}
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

// isGeminiFastModel reports whether the model supports disabling thinking.
// Gemini 3.x flash/lite models spend most of a small output budget on hidden
// reasoning, so Voicer turns it off to keep answers complete.
func isGeminiFastModel(model string) bool {
	name := strings.ToLower(model)
	return strings.Contains(name, "flash") || strings.Contains(name, "lite")
}
