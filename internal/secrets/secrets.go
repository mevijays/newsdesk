// Package secrets keeps passwords and API keys encrypted in the database, with
// the key in the operating system's keychain.
package secrets

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"newsdesk/internal/core"
)

var (
	// ErrKeyMissing means encrypted values exist but the keychain no longer has
	// their key, so they are lost. Delete still works; once every value has been
	// deleted, Set creates a new key.
	ErrKeyMissing = errors.New("the key for the saved passwords is missing from the keychain")
	// ErrUndecryptable means the keychain has a key, but the value was encrypted
	// with another one or has been altered. Setting the value again repairs it.
	ErrUndecryptable = errors.New("the saved value cannot be decrypted")
)

const keySize = 32

// Vault implements core.Secrets. It is safe for concurrent use.
type Vault struct {
	db   *sql.DB
	keys KeyStore

	mu   sync.Mutex
	aead cipher.AEAD // nil until the key is first needed
}

var _ core.Secrets = (*Vault)(nil)

// New uses the secrets table of db, which internal/store creates.
func New(db *sql.DB, keys KeyStore) *Vault { return &Vault{db: db, keys: keys} }

// Set encrypts and stores value, replacing any earlier one.
func (v *Vault) Set(ctx context.Context, name, value string) error {
	if name == "" {
		return errors.New("save secret: the name is empty")
	}
	aead, err := v.cipher(ctx, true)
	if err != nil {
		return fmt.Errorf("save secret %s: %w", name, err)
	}
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce) // never fails
	_, err = v.db.ExecContext(ctx, `INSERT INTO secrets (name, nonce, ciphertext, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET nonce = excluded.nonce, ciphertext = excluded.ciphertext, updated_at = excluded.updated_at`,
		name, nonce, aead.Seal(nil, nonce, []byte(value), []byte(name)), time.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("save secret %s: %w", name, err)
	}
	return nil
}

// Get returns core.ErrNotFound for an unknown name without opening the keychain.
func (v *Vault) Get(ctx context.Context, name string) (string, error) {
	var nonce, ciphertext []byte
	err := v.db.QueryRowContext(ctx, `SELECT nonce, ciphertext FROM secrets WHERE name = ?`, name).Scan(&nonce, &ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("secret %s: %w", name, err)
	}
	aead, err := v.cipher(ctx, false)
	if err != nil {
		return "", fmt.Errorf("secret %s: %w", name, err)
	}
	if len(nonce) != aead.NonceSize() { // Open would panic
		return "", fmt.Errorf("secret %s: %w", name, ErrUndecryptable)
	}
	value, err := aead.Open(nil, nonce, ciphertext, []byte(name))
	if err != nil {
		return "", fmt.Errorf("secret %s: %w", name, ErrUndecryptable)
	}
	return string(value), nil
}

// Delete removes a value. Deleting an unknown name is not an error.
func (v *Vault) Delete(ctx context.Context, name string) error {
	if _, err := v.db.ExecContext(ctx, `DELETE FROM secrets WHERE name = ?`, name); err != nil {
		return fmt.Errorf("delete secret %s: %w", name, err)
	}
	return nil
}

// cipher loads the master key once. With create set it makes one on first use.
func (v *Vault) cipher(ctx context.Context, create bool) (cipher.AEAD, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.aead != nil {
		return v.aead, nil
	}
	key, err := v.keys.Load()
	if errors.Is(err, core.ErrNotFound) {
		if !create {
			return nil, ErrKeyMissing
		}
		key, err = v.createKey(ctx)
	}
	if err != nil {
		return nil, err
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("the key in the keychain has %d bytes instead of %d", len(key), keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	v.aead = aead
	return aead, nil
}

// createKey holds the database write lock while it looks again and creates the
// key, so a second Vault or process on the same database cannot do so as well.
func (v *Vault) createKey(ctx context.Context) ([]byte, error) {
	conn, err := v.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return nil, err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`) // nothing is written

	key, err := v.keys.Load()
	if !errors.Is(err, core.ErrNotFound) {
		return key, err
	}
	var used bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM secrets)`).Scan(&used); err != nil {
		return nil, err
	}
	if used {
		return nil, ErrKeyMissing
	}
	key = make([]byte, keySize)
	rand.Read(key)
	if err := v.keys.Save(key); err != nil {
		return nil, err
	}
	// The macOS "security" tool can report success without storing anything.
	// Find out now, not at the next launch when the passwords are unreadable.
	stored, err := v.keys.Load()
	if err != nil {
		return nil, fmt.Errorf("check the new key: %w", err)
	}
	if !bytes.Equal(stored, key) {
		return nil, errors.New("check the new key: the keychain returned a different one")
	}
	return key, nil
}
