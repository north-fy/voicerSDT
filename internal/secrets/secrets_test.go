package secrets

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestMemoryStore(t *testing.T) {
	store := NewMemory()

	if _, err := store.Get("deepgram"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get on empty store: err = %v, want ErrNotFound", err)
	}
	if err := store.Set("deepgram", "secret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	value, err := store.Get("deepgram")
	if err != nil || value != "secret" {
		t.Fatalf("Get = %q, %v", value, err)
	}
	if err := store.Delete("deepgram"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get("deepgram"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete: err = %v", err)
	}
	// Deleting a missing item is a no-op.
	if err := store.Delete("deepgram"); err != nil {
		t.Fatalf("second Delete: %v", err)
	}
}

func TestNewStoreFromEnv(t *testing.T) {
	t.Setenv("VOICER_KEYCHAIN_DISABLED", "1")
	if _, ok := NewStoreFromEnv().(*Memory); !ok {
		t.Fatal("VOICER_KEYCHAIN_DISABLED did not select the memory store")
	}

	t.Setenv("VOICER_KEYCHAIN_DISABLED", "")
	if _, ok := NewStoreFromEnv().(*Keychain); !ok {
		t.Fatal("default store is not the Keychain")
	}
}

// TestKeychainRoundTrip touches the real Keychain and is opt-in.
func TestKeychainRoundTrip(t *testing.T) {
	if os.Getenv("VOICER_KEYCHAIN_TEST") != "1" {
		t.Skip("set VOICER_KEYCHAIN_TEST=1 to exercise the system credential store")
	}
	store := NewKeychain()
	account := fmt.Sprintf("voicer-test-%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = store.Delete(account) })

	if err := store.Delete(account); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get before Set: err = %v, want ErrNotFound", err)
	}
	if err := store.Set(account, "secret-value"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	value, err := store.Get(account)
	if err != nil || value != "secret-value" {
		t.Fatalf("Get = %q, %v", value, err)
	}
	if err := store.Set(account, "updated"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if value, _ := store.Get(account); value != "updated" {
		t.Fatalf("updated value = %q", value)
	}
	if err := store.Delete(account); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}
