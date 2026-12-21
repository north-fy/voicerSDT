package services

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/north/voicer/internal/llm"
	"github.com/north/voicer/internal/secrets"
	"github.com/north/voicer/internal/settings"
)

// Keychain account names. They are stable: renaming one loses the stored key.
const (
	keyDeepgram  = "deepgram"
	keyOpenAI    = "openai"
	keyAnthropic = "anthropic"
	keyGemini    = "gemini"
)

// ContextPayload is the candidate profile exchanged with the UI.
type ContextPayload struct {
	Topic    string `json:"topic"`
	Skills   string `json:"skills"`
	Prompt   string `json:"prompt"`
	Language string `json:"language"`
	Style    string `json:"style"`
}

// PresetPayload is a named candidate profile.
type PresetPayload struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Context ContextPayload `json:"context"`
}

// SettingsPayload is the full settings document returned to the UI.
type SettingsPayload struct {
	Profiles map[string]settings.LLM `json:"profiles"`
	Context  ContextPayload          `json:"context"`
	Presets  []PresetPayload         `json:"presets"`
	Provider string                  `json:"provider"`
	Model    string                  `json:"model"`
	BaseURL  string                  `json:"baseUrl"`
}

// SettingsInput is the editable part of the settings document.
type SettingsInput struct {
	Context  ContextPayload `json:"context"`
	Provider string         `json:"provider"`
	Model    string         `json:"model"`
	BaseURL  string         `json:"baseUrl"`
}

// KeyStatus describes one stored API key.
type KeyStatus struct {
	Present bool   `json:"present"`
	Source  string `json:"source,omitempty"` // keychain | env
}

// KeysStatusPayload reports which provider keys Voicer can see.
type KeysStatusPayload struct {
	Deepgram  KeyStatus `json:"deepgram"`
	OpenAI    KeyStatus `json:"openai"`
	Anthropic KeyStatus `json:"anthropic"`
	Gemini    KeyStatus `json:"gemini"`
}

// Settings returns the persisted profile and provider preferences.
func (s *AppService) Settings() SettingsPayload {
	s.mu.Lock()
	cfg := s.settings
	s.mu.Unlock()
	return settingsPayload(cfg)
}

// SaveSettings validates and persists the editable settings.
func (s *AppService) SaveSettings(input SettingsInput) (SettingsPayload, error) {
	provider := strings.ToLower(strings.TrimSpace(input.Provider))
	if provider != "" && !llm.KnownProvider(provider) {
		return SettingsPayload{}, fmt.Errorf("unknown LLM provider %q (use openai, anthropic or gemini)", input.Provider)
	}

	if provider == "" && (strings.TrimSpace(input.BaseURL) != "" || strings.TrimSpace(input.Model) != "") {
		return SettingsPayload{}, errors.New("для своей модели или Base URL выбери провайдера")
	}
	ctx := settings.Context{
		Topic:        strings.TrimSpace(input.Context.Topic),
		Skills:       strings.TrimSpace(input.Context.Skills),
		CustomPrompt: strings.TrimSpace(input.Context.Prompt),
		Language:     strings.TrimSpace(input.Context.Language),
		Style:        strings.TrimSpace(input.Context.Style),
	}
	if ctx.Language == "" {
		ctx.Language = "ru"
	}
	if ctx.Style == "" {
		ctx.Style = settings.Defaults().Context.Style
	}

	s.mu.Lock()
	cfg := s.settings
	cfg.Profiles = providerProfiles(cfg)
	cfg.Context = ctx
	cfg.LLM = settings.LLM{
		Provider: provider,
		Model:    strings.TrimSpace(input.Model),
		BaseURL:  strings.TrimSpace(input.BaseURL),
	}
	if err := s.settingsStore.Save(cfg); err != nil {
		s.mu.Unlock()
		return SettingsPayload{}, err
	}
	s.settings = cfg
	s.mu.Unlock()

	log.Printf("voicer: settings saved (provider=%q model=%q language=%q presets=%d)",
		provider, cfg.LLM.Model, ctx.Language, len(cfg.Presets))
	return settingsPayload(cfg), nil
}

// SavePreset creates a preset, replacing one with the same name.
func (s *AppService) SavePreset(name string, ctx ContextPayload) (SettingsPayload, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return SettingsPayload{}, errors.New("укажи название пресета")
	}

	preset := settings.Preset{
		ID:      newPresetID(),
		Name:    name,
		Context: contextFromPayload(ctx),
	}

	s.mu.Lock()
	cfg := s.settings
	replaced := false
	for i := range cfg.Presets {
		if strings.EqualFold(cfg.Presets[i].Name, name) {
			preset.ID = cfg.Presets[i].ID
			cfg.Presets[i] = preset
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.Presets = append(cfg.Presets, preset)
	}
	if err := s.settingsStore.Save(cfg); err != nil {
		s.mu.Unlock()
		return SettingsPayload{}, err
	}
	s.settings = cfg
	s.mu.Unlock()

	log.Printf("voicer: preset saved %q (total=%d)", name, len(cfg.Presets))
	return settingsPayload(cfg), nil
}

// DeletePreset removes a preset by id.
func (s *AppService) DeletePreset(id string) (SettingsPayload, error) {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	cfg := s.settings
	kept := make([]settings.Preset, 0, len(cfg.Presets))
	for _, preset := range cfg.Presets {
		if preset.ID != id {
			kept = append(kept, preset)
		}
	}
	if len(kept) == len(cfg.Presets) {
		s.mu.Unlock()
		return SettingsPayload{}, errors.New("пресет не найден")
	}
	cfg.Presets = kept
	if err := s.settingsStore.Save(cfg); err != nil {
		s.mu.Unlock()
		return SettingsPayload{}, err
	}
	s.settings = cfg
	s.mu.Unlock()

	log.Printf("voicer: preset deleted (total=%d)", len(kept))
	return settingsPayload(cfg), nil
}

// SetKey stores an API key in the Keychain. An empty value deletes it.
// name is one of deepgram, openai, anthropic, gemini.
func (s *AppService) SetKey(name, value string) error {
	if cloudURL != "" {
		return errors.New("ключи управляются сервером Voicer")
	}
	account, ok := keyAccount(name)
	if !ok {
		return fmt.Errorf("unknown key %q", name)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return s.DeleteKey(name)
	}
	if s.secrets == nil {
		return errors.New("keychain is unavailable")
	}
	if err := s.secrets.Set(account, value); err != nil {
		return err
	}
	log.Printf("voicer: key saved for %s", account)
	return nil
}

// DeleteKey removes an API key from the Keychain.
func (s *AppService) DeleteKey(name string) error {
	if cloudURL != "" {
		return errors.New("ключи управляются сервером Voicer")
	}
	account, ok := keyAccount(name)
	if !ok {
		return fmt.Errorf("unknown key %q", name)
	}
	if s.secrets == nil {
		return errors.New("keychain is unavailable")
	}
	if err := s.secrets.Delete(account); err != nil {
		return err
	}
	log.Printf("voicer: key deleted for %s", account)
	return nil
}

// KeysStatus reports which keys are available and where they come from.
func (s *AppService) KeysStatus() KeysStatusPayload {
	if cloudURL != "" {
		return KeysStatusPayload{}
	}
	key, source := s.deepgramKey()
	return KeysStatusPayload{
		Deepgram:  KeyStatus{Present: key != "", Source: source},
		OpenAI:    s.keyStatus(keyOpenAI),
		Anthropic: s.keyStatus(keyAnthropic),
		Gemini:    s.keyStatus(keyGemini),
	}
}

func (s *AppService) keyStatus(account string) KeyStatus {
	value, source := s.getSecret(account)
	return KeyStatus{Present: value != "", Source: source}
}

// getSecret prefers the Keychain and falls back to environment variables, so
// existing .env.local setups keep working while the UI migrates keys.
func (s *AppService) getSecret(account string) (string, string) {
	if s.secrets != nil {
		value, err := s.secrets.Get(account)
		switch {
		case err == nil && strings.TrimSpace(value) != "":
			return strings.TrimSpace(value), "keychain"
		case err != nil && !errors.Is(err, secrets.ErrNotFound):
			log.Printf("voicer: keychain read for %s failed: %v", account, err)
		}
	}
	for _, name := range envNames(account) {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value, "env"
		}
	}
	return "", ""
}

// deepgramKey resolves the STT key.
func (s *AppService) deepgramKey() (string, string) {
	if cloudURL != "" {
		token, _ := s.secrets.Get(tokenName)
		return token, "Voicer"
	}
	if os.Getenv("VOICER_STT_PROVIDER") == "aitunnel" {
		return strings.TrimSpace(os.Getenv("AITUNNEL_STT_API_KEY")), "env"
	}
	return s.getSecret(keyDeepgram)
}

// Resolve all fields from one snapshot even if settings change during a Keychain lookup.
func (s *AppService) llmLookup() func(string) string {
	if cloudURL != "" {
		token, _ := s.deepgramKey()
		return func(name string) string {
			return map[string]string{"VOICER_LLM_PROVIDER": "openai", "VOICER_LLM_BASE_URL": cloudURL + "/v1", "VOICER_LLM_MODEL": "deepseek-v4.1-flash-1214", "OPENAI_API_KEY": token}[name]
		}
	}
	cfg := s.currentLLM()
	provider := strings.ToLower(envOr("VOICER_LLM_PROVIDER", cfg.Provider))
	return func(name string) string {
		if account, ok := accountForEnv(name); ok {
			value, _ := s.getSecret(account)
			return value
		}
		switch name {
		case "VOICER_LLM_PROVIDER":
			return provider
		case "VOICER_LLM_MODEL", "VOICER_LLM_BASE_URL":
			if value := strings.TrimSpace(os.Getenv(name)); value != "" &&
				(name != "VOICER_LLM_BASE_URL" || strings.TrimSpace(os.Getenv("VOICER_LLM_PROVIDER")) != "") {
				return value
			}
			// Never reuse a saved endpoint with an auto-selected or overridden provider.
			if provider == "" || provider != cfg.Provider {
				return ""
			}
			if name == "VOICER_LLM_MODEL" {
				return cfg.Model
			}
			return cfg.BaseURL
		}
		return ""
	}
}

func (s *AppService) currentLLM() settings.LLM {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.LLM
}

func (s *AppService) currentContext() settings.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.Context
}

// Copy on write so a failed save never modifies the live configuration.
// Include the active profile to migrate pre-profile settings transparently.
func providerProfiles(cfg settings.Settings) map[string]settings.LLM {
	profiles := make(map[string]settings.LLM)
	maps.Copy(profiles, cfg.Profiles)
	if cfg.LLM.Provider != "" {
		profiles[cfg.LLM.Provider] = cfg.LLM
	}
	return profiles
}

func settingsPayload(cfg settings.Settings) SettingsPayload {
	presets := make([]PresetPayload, 0, len(cfg.Presets))
	for _, preset := range cfg.Presets {
		presets = append(presets, PresetPayload{
			ID:      preset.ID,
			Name:    preset.Name,
			Context: contextPayload(preset.Context),
		})
	}
	return SettingsPayload{
		Context:  contextPayload(cfg.Context),
		Presets:  presets,
		Profiles: providerProfiles(cfg),
		Provider: cfg.LLM.Provider,
		Model:    cfg.LLM.Model,
		BaseURL:  cfg.LLM.BaseURL,
	}
}

func contextPayload(ctx settings.Context) ContextPayload {
	return ContextPayload{
		Topic:    ctx.Topic,
		Skills:   ctx.Skills,
		Prompt:   ctx.CustomPrompt,
		Language: ctx.Language,
		Style:    ctx.Style,
	}
}

func contextFromPayload(ctx ContextPayload) settings.Context {
	return settings.Context{
		Topic:        strings.TrimSpace(ctx.Topic),
		Skills:       strings.TrimSpace(ctx.Skills),
		CustomPrompt: strings.TrimSpace(ctx.Prompt),
		Language:     strings.TrimSpace(ctx.Language),
		Style:        strings.TrimSpace(ctx.Style),
	}
}

func keyAccount(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case keyDeepgram:
		return keyDeepgram, true
	case keyOpenAI:
		return keyOpenAI, true
	case keyAnthropic:
		return keyAnthropic, true
	case keyGemini:
		return keyGemini, true
	default:
		return "", false
	}
}

func accountForEnv(name string) (string, bool) {
	switch name {
	case "DEEPGRAM_API_KEY":
		return keyDeepgram, true
	case "OPENAI_API_KEY":
		return keyOpenAI, true
	case "ANTHROPIC_API_KEY":
		return keyAnthropic, true
	case "GEMINI_API_KEY", "GOOGLE_API_KEY":
		return keyGemini, true
	default:
		return "", false
	}
}

func envNames(account string) []string {
	switch account {
	case keyDeepgram:
		return []string{"DEEPGRAM_API_KEY"}
	case keyOpenAI:
		return []string{"OPENAI_API_KEY"}
	case keyAnthropic:
		return []string{"ANTHROPIC_API_KEY"}
	case keyGemini:
		return []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}
	default:
		return nil
	}
}

func newPresetID() string {
	return "p" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// firstNonEmpty returns the first trimmed non-empty value.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
