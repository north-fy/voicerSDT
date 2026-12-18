package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/north/voicer/internal/llm"
	"github.com/north/voicer/internal/secrets"
	"github.com/north/voicer/internal/settings"
)

func newConfigService(t *testing.T) (*AppService, *settings.Store, *secrets.Memory) {
	t.Helper()
	store := settings.NewStoreAt(t.TempDir())
	keys := secrets.NewMemory()
	return newAppService(store, keys), store, keys
}

func TestSaveSettingsPersistsAcrossRestart(t *testing.T) {
	clearLLMEnv(t)
	s, store, keys := newConfigService(t)

	got, err := s.SaveSettings(SettingsInput{
		Context: ContextPayload{
			Topic:    "Rust backend",
			Skills:   "Rust, Tokio",
			Prompt:   "Без воды",
			Language: "en",
			Style:    "short",
		},
		Provider: "gemini",
		Model:    "gemini-3.5-flash",
		BaseURL:  "https://example.test",
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if got.Context.Topic != "Rust backend" || got.Provider != "gemini" {
		t.Fatalf("payload = %+v", got)
	}

	// A fresh service over the same file must see the saved profile.
	restarted := newAppService(store, keys)
	loaded := restarted.Settings()
	if loaded.Context != got.Context {
		t.Fatalf("context after restart = %+v, want %+v", loaded.Context, got.Context)
	}
	if loaded.Provider != "gemini" || loaded.Model != "gemini-3.5-flash" {
		t.Fatalf("llm after restart = %+v", loaded)
	}
}

func TestSaveSettingsRejectsUnknownProvider(t *testing.T) {
	s, _, _ := newConfigService(t)

	if _, err := s.SaveSettings(SettingsInput{Provider: "unknown"}); err == nil {
		t.Fatal("SaveSettings accepted an unknown provider")
	}
}

func TestPresets(t *testing.T) {
	s, _, _ := newConfigService(t)

	payload, err := s.SavePreset("Go", ContextPayload{Topic: "Go backend", Skills: "Go", Language: "ru"})
	if err != nil {
		t.Fatalf("SavePreset: %v", err)
	}
	if len(payload.Presets) != 1 || payload.Presets[0].Name != "Go" {
		t.Fatalf("presets = %+v", payload.Presets)
	}
	id := payload.Presets[0].ID

	// Saving the same name updates the existing preset instead of duplicating.
	payload, err = s.SavePreset("go", ContextPayload{Topic: "Go backend II", Language: "en"})
	if err != nil {
		t.Fatalf("SavePreset update: %v", err)
	}
	if len(payload.Presets) != 1 || payload.Presets[0].ID != id {
		t.Fatalf("presets after update = %+v", payload.Presets)
	}
	if payload.Presets[0].Context.Topic != "Go backend II" {
		t.Fatalf("preset was not updated: %+v", payload.Presets[0])
	}

	payload, err = s.DeletePreset(id)
	if err != nil {
		t.Fatalf("DeletePreset: %v", err)
	}
	if len(payload.Presets) != 0 {
		t.Fatalf("presets after delete = %+v", payload.Presets)
	}
	if _, err := s.DeletePreset(id); err == nil {
		t.Fatal("deleting a missing preset returned nil error")
	}
}

func TestKeysStatusAndDelete(t *testing.T) {
	clearLLMEnv(t)
	s, _, _ := newConfigService(t)

	if status := s.KeysStatus(); status.Deepgram.Present || status.OpenAI.Present {
		t.Fatalf("empty status = %+v", status)
	}

	if err := s.SetKey("deepgram", "dg-key"); err != nil {
		t.Fatalf("SetKey: %v", err)
	}
	status := s.KeysStatus()
	if !status.Deepgram.Present || status.Deepgram.Source != "keychain" {
		t.Fatalf("deepgram status = %+v", status.Deepgram)
	}

	// Environment keys still work and are labelled as such.
	t.Setenv("OPENAI_API_KEY", "env-key")
	if status := s.KeysStatus(); !status.OpenAI.Present || status.OpenAI.Source != "env" {
		t.Fatalf("openai status = %+v", status.OpenAI)
	}

	if err := s.DeleteKey("deepgram"); err != nil {
		t.Fatalf("DeleteKey: %v", err)
	}
	if status := s.KeysStatus(); status.Deepgram.Present {
		t.Fatalf("deepgram still present: %+v", status.Deepgram)
	}

	if err := s.SetKey("unknown", "x"); err == nil {
		t.Fatal("SetKey accepted an unknown name")
	}
}

func TestDeepgramKeyPrefersKeychain(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "env-key")
	s, _, keys := newConfigService(t)
	if err := keys.Set(keyDeepgram, "keychain-key"); err != nil {
		t.Fatal(err)
	}

	key, source := s.deepgramKey()
	if key != "keychain-key" || source != "keychain" {
		t.Fatalf("key = %q source = %q, want keychain", key, source)
	}
	if !s.DeepgramKeyPresent() {
		t.Fatal("DeepgramKeyPresent = false")
	}
}

func TestLLMEnvUsesSettingsAndKeychain(t *testing.T) {
	clearLLMEnv(t)
	s, _, keys := newConfigService(t)
	if _, err := s.SaveSettings(SettingsInput{
		Context:  ContextPayload{Language: "ru"},
		Provider: "gemini",
		Model:    "gemini-3.5-flash",
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if err := keys.Set(keyGemini, "gemini-key"); err != nil {
		t.Fatal(err)
	}

	if got := s.llmLookup()("GEMINI_API_KEY"); got != "gemini-key" {
		t.Fatalf("key = %q", got)
	}
	if got := s.llmLookup()("VOICER_LLM_PROVIDER"); got != "gemini" {
		t.Fatalf("provider = %q", got)
	}
	if got := s.llmLookup()("VOICER_LLM_MODEL"); got != "gemini-3.5-flash" {
		t.Fatalf("model = %q", got)
	}

	// Explicit environment variables still win for dev runs.
	t.Setenv("VOICER_LLM_MODEL", "env-model")
	if got := s.llmLookup()("VOICER_LLM_MODEL"); got != "env-model" {
		t.Fatalf("env model = %q", got)
	}
}

func TestAskUsesSavedContextAndLanguage(t *testing.T) {
	clearLLMEnv(t)

	type request struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	requests := make(chan request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body request
		_ = json.NewDecoder(r.Body).Decode(&body)
		requests <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	s, _, keys := newConfigService(t)
	if err := keys.Set(keyOpenAI, "test-key"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSettings(SettingsInput{
		Context: ContextPayload{
			Topic:    "Rust backend",
			Skills:   "Rust, Tokio",
			Prompt:   "Без воды",
			Language: "en",
			Style:    "short",
		},
		Provider: "openai",
		Model:    "test-model",
		BaseURL:  srv.URL,
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	s.Ask(AskInput{Question: "Что такое ownership?"})

	select {
	case body := <-requests:
		if len(body.Messages) != 2 {
			t.Fatalf("messages = %+v", body.Messages)
		}
		system := body.Messages[0].Content
		for _, want := range []string{"Rust backend", "Rust, Tokio", "Без воды", "Язык ответа: en", "Формат: short"} {
			if !strings.Contains(system, want) {
				t.Fatalf("system prompt is missing %q:\n%s", want, system)
			}
		}
		if user := body.Messages[1].Content; !strings.Contains(user, "Что такое ownership?") {
			t.Fatalf("user prompt = %q", user)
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

func TestProviderIsolation(t *testing.T) {
	clearLLMEnv(t)
	s, store, keys := newConfigService(t)
	if err := keys.Set(keyGemini, "stored"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GEMINI_API_KEY", "environment")
	if _, err := s.SaveSettings(SettingsInput{Provider: "openai", BaseURL: "https://gateway.test", Model: "custom"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VOICER_LLM_BASE_URL", "https://unbound.test")
	if got := s.llmLookup()("VOICER_LLM_BASE_URL"); got != "https://gateway.test" {
		t.Fatal("unbound environment URL replaced saved address")
	}
	t.Setenv("VOICER_LLM_BASE_URL", "")
	t.Setenv("VOICER_LLM_PROVIDER", "gemini")
	cfg, err := llm.Resolve(s.llmLookup())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "stored" || cfg.BaseURL == "https://gateway.test" || cfg.Model == "custom" {
		t.Fatal("provider override reused wrong key or profile")
	}
	if _, err := s.SaveSettings(SettingsInput{Provider: "gemini"}); err != nil {
		t.Fatal(err)
	}
	saved := newAppService(store, keys).Settings()
	if saved.Profiles["openai"].BaseURL != "https://gateway.test" || saved.BaseURL != "" {
		t.Fatal("profiles not isolated after restart")
	}
	if _, err := s.SaveSettings(SettingsInput{BaseURL: "https://gateway.test"}); err == nil {
		t.Fatal("auto mode accepted a custom endpoint")
	}
}
