//go:build !windows

package secrets

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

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
