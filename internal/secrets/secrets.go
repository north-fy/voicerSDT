// Package secrets stores API keys in the operating system credential store.
package secrets

import (
	"errors"
	"os"
	"sync"
)

// Service groups all Voicer keychain items.
const Service = "dev.north.voicer"

// ErrNotFound is returned when the account has no stored secret.
var ErrNotFound = errors.New("secret not found")

// Store is the key/value contract shared by Keychain and tests.
type Store interface {
	Get(account string) (string, error)
	Set(account, secret string) error
	Delete(account string) error
}

// NewStoreFromEnv returns the Keychain store, or an in-memory store when
// VOICER_KEYCHAIN_DISABLED=1 (tests and throwaway dev runs).
func NewStoreFromEnv() Store {
	if os.Getenv("VOICER_KEYCHAIN_DISABLED") == "1" {
		return NewMemory()
	}
	return NewKeychain()
}

// Memory is an in-memory Store for tests and VOICER_KEYCHAIN_DISABLED runs.
type Memory struct {
	mu     sync.Mutex
	values map[string]string
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{values: map[string]string{}}
}

// Get implements Store.
func (m *Memory) Get(account string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.values[account]
	if !ok {
		return "", ErrNotFound
	}
	return value, nil
}

// Set implements Store.
func (m *Memory) Set(account, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[account] = secret
	return nil
}

// Delete implements Store.
func (m *Memory) Delete(account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, account)
	return nil
}
