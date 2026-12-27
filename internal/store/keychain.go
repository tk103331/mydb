package store

import (
	"errors"

	"github.com/egoist/mygo"
)

// KeychainSecrets keeps passwords in the system credential store through
// mygo.Secrets, falling back to Fallback where no keychain works (Linux
// without libsecret, headless sessions, or a denied prompt).
type KeychainSecrets struct {
	Fallback SecretStore
}

// Get returns the secret under key. When the keychain has no entry (or is
// unavailable), the fallback file is checked too, so a password saved while
// no keyring was working still opens after one appears.
func (k KeychainSecrets) Get(key string) (string, error) {
	b, err := mygo.Secrets.Get(key)
	if err == nil && len(b) > 0 {
		return string(b), nil
	}
	if k.Fallback != nil {
		if v, ferr := k.Fallback.Get(key); ferr == nil && v != "" {
			return v, nil
		}
	}
	if err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
		return "", nil
	}
	return "", nil
}

// Set stores a secret in the keychain, or the fallback when that fails.
func (k KeychainSecrets) Set(key, value string) error {
	if err := mygo.Secrets.Set(key, []byte(value)); err == nil {
		if k.Fallback != nil {
			_ = k.Fallback.Delete(key)
		}
		return nil
	}
	if k.Fallback != nil {
		return k.Fallback.Set(key, value)
	}
	return nil
}

// Delete removes a secret from both stores.
func (k KeychainSecrets) Delete(key string) error {
	_ = mygo.Secrets.Delete(key)
	if k.Fallback != nil {
		return k.Fallback.Delete(key)
	}
	return nil
}
