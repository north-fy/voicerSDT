package llm

import (
	"fmt"
	"os"
	"strings"
)

// Default endpoints and models. Every value can be overridden through the
// environment, so the app is not tied to a specific model release.
const (
	defaultOpenAIBaseURL    = "https://api.openai.com/v1"
	defaultOpenAIModel      = "gpt-4o-mini"
	defaultAnthropicBaseURL = "https://api.anthropic.com"
	defaultAnthropicModel   = "claude-3-5-haiku-latest"
	defaultGeminiBaseURL    = "https://generativelanguage.googleapis.com/v1beta"
	defaultGeminiModel      = "gemini-2.0-flash"
)

// Config is a resolved provider configuration.
type Config struct {
	Provider string
	APIKey   string
	BaseURL  string
	Model    string
}

// Status describes the current LLM configuration for the settings UI.
type Status struct {
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	KeyPresent bool   `json:"keyPresent"`
	Message    string `json:"message,omitempty"`
}

// Resolve reads the provider configuration from the environment:
//
//	VOICER_LLM_PROVIDER  openai | anthropic | gemini (auto-detected by key)
//	VOICER_LLM_MODEL     model name
//	VOICER_LLM_BASE_URL  override for self-hosted/OpenAI-compatible gateways
//	OPENAI_API_KEY / ANTHROPIC_API_KEY / GEMINI_API_KEY
func Resolve(getenv func(string) string) (Config, error) {
	requested := strings.ToLower(strings.TrimSpace(getenv("VOICER_LLM_PROVIDER")))
	provider, key, err := detectProvider(getenv, requested)
	if err != nil {
		return Config{Provider: provider}, err
	}

	baseURL := strings.TrimSpace(getenv("VOICER_LLM_BASE_URL"))
	model := strings.TrimSpace(getenv("VOICER_LLM_MODEL"))

	switch provider {
	case "openai":
		if baseURL == "" {
			baseURL = defaultOpenAIBaseURL
		}
		if model == "" {
			model = defaultOpenAIModel
		}
	case "anthropic":
		if baseURL == "" {
			baseURL = defaultAnthropicBaseURL
		}
		if model == "" {
			model = defaultAnthropicModel
		}
	case "gemini":
		if baseURL == "" {
			baseURL = defaultGeminiBaseURL
		}
		if model == "" {
			model = defaultGeminiModel
		}
	}

	return Config{Provider: provider, APIKey: key, BaseURL: baseURL, Model: model}, nil
}

// NewProvider builds the provider described by the config.
func (c Config) NewProvider() Provider {
	switch c.Provider {
	case "anthropic":
		return NewAnthropic(c.APIKey, c.BaseURL, c.Model)
	case "gemini":
		return NewGemini(c.APIKey, c.BaseURL, c.Model)
	default:
		return NewOpenAI(c.APIKey, c.BaseURL, c.Model)
	}
}

// FromEnv resolves the configuration and returns a ready provider.
func FromEnv() (Provider, error) {
	cfg, err := Resolve(os.Getenv)
	if err != nil {
		return nil, err
	}
	return cfg.NewProvider(), nil
}

// CurrentStatus reports the configuration for the UI without failing.
func CurrentStatus(getenv func(string) string) Status {
	cfg, err := Resolve(getenv)
	if err != nil {
		return Status{
			Provider:   cfg.Provider,
			KeyPresent: false,
			Message:    err.Error(),
		}
	}
	return Status{
		Provider:   cfg.Provider,
		Model:      cfg.Model,
		KeyPresent: true,
	}
}

func detectProvider(getenv func(string) string, requested string) (string, string, error) {
	if requested != "" {
		if !KnownProvider(requested) {
			return requested, "", &Error{
				Code:    CodeNotConfigured,
				Message: fmt.Sprintf("unknown LLM provider %q (use openai, anthropic or gemini)", requested),
			}
		}
		key := providerKey(getenv, requested)
		if key == "" {
			return requested, "", &Error{
				Code:    CodeKeyMissing,
				Message: fmt.Sprintf("%s is not configured for provider %q", keyEnv(requested), requested),
			}
		}
		return requested, key, nil
	}

	for _, candidate := range []string{"openai", "anthropic", "gemini"} {
		if key := providerKey(getenv, candidate); key != "" {
			return candidate, key, nil
		}
	}

	return "", "", &Error{
		Code:    CodeKeyMissing,
		Message: "LLM API key is not configured (OPENAI_API_KEY, ANTHROPIC_API_KEY or GEMINI_API_KEY)",
	}
}

func providerKey(getenv func(string) string, provider string) string {
	if provider == "gemini" {
		if key := strings.TrimSpace(getenv("GEMINI_API_KEY")); key != "" {
			return key
		}
		return strings.TrimSpace(getenv("GOOGLE_API_KEY"))
	}
	return strings.TrimSpace(getenv(keyEnv(provider)))
}

func keyEnv(provider string) string {
	switch provider {
	case "openai":
		return "OPENAI_API_KEY"
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "gemini":
		return "GEMINI_API_KEY"
	default:
		return "LLM_API_KEY"
	}
}

// KnownProvider reports whether the provider name is supported.
func KnownProvider(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "openai", "anthropic", "gemini":
		return true
	default:
		return false
	}
}
