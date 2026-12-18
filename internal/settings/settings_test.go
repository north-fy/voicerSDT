package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadMissingReturnsDefaults(t *testing.T) {
	store := NewStoreAt(t.TempDir())

	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Context.Language != "ru" {
		t.Fatalf("language = %q, want ru", cfg.Context.Language)
	}
	if cfg.Context.Topic == "" || cfg.Context.Style == "" {
		t.Fatalf("defaults are incomplete: %+v", cfg.Context)
	}
	if cfg.Version != Version {
		t.Fatalf("version = %d, want %d", cfg.Version, Version)
	}
	if cfg.Presets == nil {
		t.Fatal("presets is nil, want an empty slice")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := NewStoreAt(dir)

	want := Defaults()
	want.Context = Context{
		Topic:        "Rust backend",
		Skills:       "Rust, Tokio",
		CustomPrompt: "Без воды",
		Language:     "en",
		Style:        "short",
	}
	want.LLM = LLM{Provider: "gemini", Model: "gemini-3.5-flash", BaseURL: "https://example.test"}
	want.Presets = []Preset{{
		ID:      "p1",
		Name:    "Rust",
		Context: want.Context,
	}}

	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	info, err := os.Stat(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); runtime.GOOS != "windows" && mode != 0o600 {
		t.Fatalf("mode = %o, want 600", mode)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Context != want.Context {
		t.Fatalf("context = %+v, want %+v", got.Context, want.Context)
	}
	if got.LLM != want.LLM {
		t.Fatalf("llm = %+v, want %+v", got.LLM, want.LLM)
	}
	if len(got.Presets) != 1 || got.Presets[0].ID != "p1" || got.Presets[0].Context.Topic != "Rust backend" {
		t.Fatalf("presets = %+v", got.Presets)
	}
}

func TestLoadCorruptReturnsDefaultsAndError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStoreAt(dir)

	cfg, err := store.Load()
	if err == nil {
		t.Fatal("Load returned nil error for a corrupt file")
	}
	if cfg.Context.Language != "ru" {
		t.Fatalf("fallback language = %q, want ru", cfg.Context.Language)
	}
}

func TestNormalizeFillsMissingLanguageAndStyle(t *testing.T) {
	dir := t.TempDir()
	store := NewStoreAt(dir)
	cfg := Defaults()
	cfg.Context.Language = ""
	cfg.Context.Style = ""

	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Context.Language != "ru" {
		t.Fatalf("language = %q, want ru", got.Context.Language)
	}
	if got.Context.Style == "" {
		t.Fatal("style is empty after normalization")
	}
}
