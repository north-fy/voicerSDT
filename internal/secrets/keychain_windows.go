package secrets

import (
	"errors"
	"strings"

	"github.com/danieljoos/wincred"
)

// Keychain stores generic credentials in the current user's Windows vault.
type Keychain struct{}

func NewKeychain() *Keychain { return &Keychain{} }

func (*Keychain) Get(account string) (string, error) {
	c, err := wincred.GetGenericCredential(Service + "/" + account)
	if errors.Is(err, wincred.ErrElementNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return string(c.CredentialBlob), nil
}

func (k *Keychain) Set(account, secret string) error {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return k.Delete(account)
	}
	c := wincred.NewGenericCredential(Service + "/" + account)
	c.UserName = account
	c.CredentialBlob = []byte(secret)
	return c.Write()
}

func (*Keychain) Delete(account string) error {
	err := wincred.NewGenericCredential(Service + "/" + account).Delete()
	if errors.Is(err, wincred.ErrElementNotFound) {
		return nil
	}
	return err
}
