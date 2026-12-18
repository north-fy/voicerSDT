// Package settings persists the candidate profile and preset list as JSON.
//
// Keys are never stored here: they live in the macOS Keychain (see package
// secrets). The file is written atomically with 0600 permissions in the user's
// config directory (or VOICER_CONFIG_DIR when set).
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Version is the on-disk schema version.
const Version = 1

// Context is the candidate profile used to build answer prompts.
type Context struct {
	Topic        string `json:"topic"`
	Skills       string `json:"skills"`
	CustomPrompt string `json:"customPrompt"`
	Language     string `json:"language"`
	Style        string `json:"style"`
}

// Preset is a named candidate profile.
type Preset struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Context Context `json:"context"`
}

// LLM is the preferred answer provider. Empty fields mean auto-detection or
// provider defaults; environment variables still override them for dev.
type LLM struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl"`
}

// Settings is the persisted document.
type Settings struct {
	Version  int            `json:"version"`
	Context  Context        `json:"context"`
	Presets  []Preset       `json:"presets"`
	LLM      LLM            `json:"llm"`
	Profiles map[string]LLM `json:"profiles,omitempty"`
}

// Defaults returns the profile shown on first launch.
func Defaults() Settings {
	return Settings{
		Version: Version,
		Context: Context{
			Topic:        "Go backend, senior",
			Skills:       "Go, PostgreSQL, Kubernetes, gRPC",
			CustomPrompt: "Отвечай как практикующий инженер, кратко и по делу.",
			Language:     "ru",
			Style:        "кратко, структурированно, готовыми к произнесению фразами",
		},
		Presets: []Preset{},
	}
}

// Store reads and writes the settings file.
type Store struct {
	path string
}

// NewStore returns the default store. VOICER_CONFIG_DIR overrides the
// directory, which keeps tests and dev runs away from the real profile.
func NewStore() (*Store, error) {
	dir := strings.TrimSpace(os.Getenv("VOICER_CONFIG_DIR"))
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("cannot resolve config directory: %w", err)
		}
		dir = filepath.Join(base, "Voicer")
	}
	return NewStoreAt(dir), nil
}

// NewStoreAt returns a store rooted at dir.
func NewStoreAt(dir string) *Store {
	return &Store{path: filepath.Join(dir, "settings.json")}
}

// Path is the settings file location.
func (s *Store) Path() string { return s.path }

// Load reads the document. A missing file returns defaults without an error;
// a corrupt file returns defaults plus the parse error so the caller can log it.
func (s *Store) Load() (Settings, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), fmt.Errorf("cannot read settings: %w", err)
	}
	var cfg Settings
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Defaults(), fmt.Errorf("cannot parse settings: %w", err)
	}
	cfg.normalize()
	return cfg, nil
}

// Save writes the document atomically.
func (s *Store) Save(cfg Settings) error {
	cfg.normalize()
	cfg.Version = Version

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot encode settings: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return fmt.Errorf("cannot create settings file: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("cannot restrict settings file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("cannot write settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cannot close settings file: %w", err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("cannot replace settings file: %w", err)
	}
	return nil
}

func (s *Settings) normalize() {
	if s.Context.Language == "" {
		s.Context.Language = "ru"
	}
	if s.Context.Style == "" {
		s.Context.Style = Defaults().Context.Style
	}
	if s.Presets == nil {
		s.Presets = []Preset{}
	}
}
