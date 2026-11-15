package llm

import (
	"strings"
	"testing"
)

func envMap(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestResolveExplicitProvider(t *testing.T) {
	env := envMap(map[string]string{
		"VOICER_LLM_PROVIDER": "openai",
		"OPENAI_API_KEY":      "key",
		"VOICER_LLM_MODEL":    "custom-model",
	})
	cfg, err := Resolve(env)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if cfg.Provider != "openai" || cfg.Model != "custom-model" {
		t.Fatalf("config = %+v", cfg)
	}
	if cfg.BaseURL != defaultOpenAIBaseURL {
		t.Fatalf("base URL = %q", cfg.BaseURL)
	}
}

func TestResolveAutoDetectsProvider(t *testing.T) {
	cases := []struct {
		env      map[string]string
		provider string
	}{
		{map[string]string{"OPENAI_API_KEY": "k"}, "openai"},
		{map[string]string{"ANTHROPIC_API_KEY": "k"}, "anthropic"},
		{map[string]string{"GEMINI_API_KEY": "k"}, "gemini"},
		{map[string]string{"GOOGLE_API_KEY": "k"}, "gemini"},
		// Explicit provider wins over the auto-detection order.
		{map[string]string{"OPENAI_API_KEY": "k", "ANTHROPIC_API_KEY": "k", "VOICER_LLM_PROVIDER": "anthropic"}, "anthropic"},
	}
	for _, tc := range cases {
		cfg, err := Resolve(envMap(tc.env))
		if err != nil {
			t.Fatalf("%v: Resolve: %v", tc.env, err)
		}
		if cfg.Provider != tc.provider {
			t.Fatalf("%v: provider = %q, want %q", tc.env, cfg.Provider, tc.provider)
		}
		if cfg.APIKey == "" {
			t.Fatalf("%v: API key is empty", tc.env)
		}
	}
}

func TestResolveErrors(t *testing.T) {
	_, err := Resolve(envMap(nil))
	if err == nil {
		t.Fatal("Resolve without keys returned nil error")
	}
	if llmErr, ok := err.(*Error); !ok || llmErr.Code != CodeKeyMissing {
		t.Fatalf("err = %#v, want %q", err, CodeKeyMissing)
	}

	_, err = Resolve(envMap(map[string]string{"VOICER_LLM_PROVIDER": "unknown", "OPENAI_API_KEY": "k"}))
	if err == nil {
		t.Fatal("Resolve with an unknown provider returned nil error")
	}
	if llmErr, ok := err.(*Error); !ok || llmErr.Code != CodeNotConfigured {
		t.Fatalf("err = %#v, want %q", err, CodeNotConfigured)
	}

	_, err = Resolve(envMap(map[string]string{"VOICER_LLM_PROVIDER": "gemini"}))
	if err == nil {
		t.Fatal("Resolve without the selected provider key returned nil error")
	}
	if !strings.Contains(err.Error(), "GEMINI_API_KEY") {
		t.Fatalf("error %q does not name the missing key", err)
	}
}

func TestCurrentStatus(t *testing.T) {
	status := CurrentStatus(envMap(map[string]string{"ANTHROPIC_API_KEY": "k"}))
	if !status.KeyPresent || status.Provider != "anthropic" {
		t.Fatalf("status = %+v", status)
	}
	if status.Model != defaultAnthropicModel {
		t.Fatalf("model = %q, want %q", status.Model, defaultAnthropicModel)
	}

	missing := CurrentStatus(envMap(nil))
	if missing.KeyPresent {
		t.Fatalf("missing status = %+v", missing)
	}
	if missing.Message == "" {
		t.Fatal("missing status has no message")
	}
}

func TestConfigNewProvider(t *testing.T) {
	cases := []struct {
		config Config
		name   string
	}{
		{Config{Provider: "openai", Model: "m"}, "openai"},
		{Config{Provider: "anthropic", Model: "m"}, "anthropic"},
		{Config{Provider: "gemini", Model: "m"}, "gemini"},
		// Unknown names fall back to the OpenAI-compatible adapter.
		{Config{Provider: "", Model: "m"}, "openai"},
	}
	for _, tc := range cases {
		if got := tc.config.NewProvider().Name(); got != tc.name {
			t.Fatalf("provider = %q, want %q", got, tc.name)
		}
	}
}
