package secrets

import (
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"

	"newsdesk/internal/core"
)

// KeyStore holds the master key outside the database.
type KeyStore interface {
	// Load returns core.ErrNotFound only when there is certainly no key. A locked
	// or failing store must return another error, or a new key would replace it.
	Load() ([]byte, error)
	Save(key []byte) error
}

const (
	keychainService = "NewsDesk"
	keychainUser    = "master-key"
)

type osKeyStore struct{}

// OSKeyStore keeps the key in macOS Keychain or Windows Credential Manager.
func OSKeyStore() KeyStore { return osKeyStore{} }

func (osKeyStore) Load() ([]byte, error) {
	s, err := keyring.Get(keychainService, keychainUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, fmt.Errorf("keychain entry: %w", core.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("read keychain: %w", err)
	}
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("read keychain: the NewsDesk entry is damaged")
	}
	return key, nil
}

func (osKeyStore) Save(key []byte) error {
	if err := keyring.Set(keychainService, keychainUser, base64.StdEncoding.EncodeToString(key)); err != nil {
		return fmt.Errorf("write keychain: %w", err)
	}
	return nil
}
