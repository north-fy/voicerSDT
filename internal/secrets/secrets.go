// Package secrets stores API keys in the macOS Keychain.
//
// The app shells out to /usr/bin/security instead of linking Security.framework:
// keychain access control then belongs to the stable system binary, so ad-hoc
// rebuilds of Voicer do not trigger new permission prompts.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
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

// Keychain stores secrets as generic passwords under Service.
type Keychain struct {
	service string
	binary  string
}

// NewKeychain returns a store backed by the macOS Keychain.
func NewKeychain() *Keychain {
	return &Keychain{service: Service, binary: "/usr/bin/security"}
}

// Get returns the stored secret or ErrNotFound.
func (k *Keychain) Get(account string) (string, error) {
	out, err := exec.Command(k.binary,
		"find-generic-password",
		"-s", k.service,
		"-a", account,
		"-w",
	).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 44 {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("keychain lookup for %q failed: %w", account, err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// Set inserts or replaces the secret. -U updates an existing item.
func (k *Keychain) Set(account, secret string) error {
	if strings.TrimSpace(secret) == "" {
		return k.Delete(account)
	}
	if err := exec.Command(k.binary,
		"add-generic-password",
		"-U",
		"-s", k.service,
		"-a", account,
		"-w", secret,
	).Run(); err != nil {
		return fmt.Errorf("keychain update for %q failed: %w", account, err)
	}
	return nil
}

// Delete removes the secret; a missing item is not an error.
func (k *Keychain) Delete(account string) error {
	err := exec.Command(k.binary,
		"delete-generic-password",
		"-s", k.service,
		"-a", account,
	).Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 44 {
			return nil
		}
		return fmt.Errorf("keychain delete for %q failed: %w", account, err)
	}
	return nil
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
