package secrets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

var ctx = context.Background()

const password = "abcd EFGH 1234 ijkl MNOP 5678"

func TestMain(m *testing.M) {
	keyring.MockInit() // never the real keychain, even by mistake
	os.Exit(m.Run())
}

type memKeys struct {
	mu           sync.Mutex
	key          []byte
	saves, loads int
	loadErr      error
	dropSaves    bool
}

func (m *memKeys) Load() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loads++
	if m.loadErr != nil {
		return nil, m.loadErr
	}
	if m.key == nil {
		return nil, core.ErrNotFound
	}
	return bytes.Clone(m.key), nil
}

func (m *memKeys) Save(key []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saves++
	if !m.dropSaves {
		m.key = bytes.Clone(key)
	}
	return nil
}

func testStore(t *testing.T) (*store.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "newsdesk.db")
	d, err := store.Open(ctx, path)
	ok(t, err)
	t.Cleanup(func() { d.Close() })
	return d, path
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantValue(t *testing.T, v *Vault, name, want string) {
	t.Helper()
	got, err := v.Get(ctx, name)
	ok(t, err)
	if got != want {
		t.Fatalf("%s has the wrong value", name)
	}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got error %v, want %v", err, want)
	}
	if strings.Contains(err.Error(), password) {
		t.Fatal("the error contains the secret")
	}
}

func TestSetGetDelete(t *testing.T) {
	d, _ := testStore(t)
	keys := &memKeys{}
	v := New(d.SQL(), keys)
	_, err := v.Get(ctx, "x")
	wantErr(t, err, core.ErrNotFound)
	ok(t, v.Delete(ctx, "x"))
	if keys.loads != 0 {
		t.Error("the keychain was opened although nothing is stored")
	}
	for _, value := range []string{password, "", "पासवर्ड \x00 \xff", strings.Repeat("k", 1<<16)} {
		ok(t, v.Set(ctx, "x", value))
		wantValue(t, v, "x", value)
		wantValue(t, New(d.SQL(), keys), "x", value) // as after a restart
	}
	if keys.saves != 1 || len(keys.key) != 32 {
		t.Errorf("%d keys created, last one with %d bytes", keys.saves, len(keys.key))
	}
	ok(t, v.Delete(ctx, "x"))
	_, err = v.Get(ctx, "x")
	wantErr(t, err, core.ErrNotFound)
	if v.Set(ctx, "", "y") == nil {
		t.Error("an empty name was accepted")
	}
}

func TestNoncesAreFresh(t *testing.T) {
	d, _ := testStore(t)
	v := New(d.SQL(), &memKeys{})
	seen := map[string]bool{}
	for range 50 {
		ok(t, v.Set(ctx, "x", password))
		var nonce, ciphertext []byte
		ok(t, d.SQL().QueryRow(`SELECT nonce, ciphertext FROM secrets`).Scan(&nonce, &ciphertext))
		if seen[string(nonce)] || seen[string(ciphertext)] || len(nonce) != 12 {
			t.Fatal("nonce or ciphertext repeated")
		}
		seen[string(nonce)], seen[string(ciphertext)] = true, true
	}
}

func TestPlainTextIsNotOnDisk(t *testing.T) {
	d, path := testStore(t)
	const marker = "marker-that-is-stored-in-plain-text"
	ok(t, d.LogActivity(ctx, "", "test", marker))
	keys := &memKeys{}
	v := New(d.SQL(), keys)
	ok(t, v.Set(ctx, core.AISecret, "to be replaced "+password))
	ok(t, v.Set(ctx, core.AISecret, password))
	ok(t, v.Set(ctx, "deleted", password))
	ok(t, v.Delete(ctx, "deleted"))

	scan := func(when string, files ...string) {
		t.Helper()
		found := false
		for _, f := range files {
			b, err := os.ReadFile(f)
			ok(t, err)
			found = found || bytes.Contains(b, []byte(marker))
			if bytes.Contains(b, []byte(password)) || bytes.Contains(b, []byte(password[:9])) {
				t.Errorf("%s: %s contains the secret", when, f)
			}
			if bytes.Contains(b, keys.key) {
				t.Errorf("%s: %s contains the master key", when, f)
			}
		}
		if !found {
			t.Errorf("%s: the marker was not found, so this scan proves nothing", when)
		}
	}
	scan("open", path, path+"-wal")
	ok(t, d.Close()) // moves everything from the -wal file to the database
	scan("closed", path)
}

func TestValuesAreBoundToTheirName(t *testing.T) {
	d, _ := testStore(t)
	v := New(d.SQL(), &memKeys{})
	ok(t, v.Set(ctx, "a", password))
	ok(t, v.Set(ctx, "b", "other"))
	for _, tamper := range []string{
		`UPDATE secrets SET (nonce, ciphertext) = (SELECT nonce, ciphertext FROM secrets WHERE name = 'a') WHERE name = 'b'`,
		`UPDATE secrets SET ciphertext = zeroblob(length(ciphertext)) WHERE name = 'b'`,
		`UPDATE secrets SET ciphertext = x'' WHERE name = 'b'`,
		`UPDATE secrets SET nonce = x'00' WHERE name = 'b'`,
	} {
		_, err := d.SQL().Exec(tamper)
		ok(t, err)
		_, err = v.Get(ctx, "b")
		wantErr(t, err, ErrUndecryptable)
	}
	ok(t, v.Set(ctx, "b", "repaired"))
	wantValue(t, v, "b", "repaired")
	wantValue(t, v, "a", password)
}

func TestConcurrentFirstUseCreatesOneKey(t *testing.T) {
	d, path := testStore(t)
	d2, err := store.Open(ctx, path)
	ok(t, err)
	defer d2.Close()
	keys := &memKeys{}
	shared := New(d.SQL(), keys)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 24 {
		v := shared
		switch i % 3 { // separate vaults, on the same and on another pool
		case 1:
			v = New(d.SQL(), keys)
		case 2:
			v = New(d2.SQL(), keys)
		}
		wg.Go(func() {
			<-start
			name := fmt.Sprint("s", i)
			if err := v.Set(ctx, name, name+password); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	if keys.saves != 1 {
		t.Fatalf("%d keys were created", keys.saves)
	}
	v := New(d.SQL(), keys)
	for i := range 24 {
		name := fmt.Sprint("s", i)
		wantValue(t, v, name, name+password)
	}
}

func TestMissingKeyIsNeverReplaced(t *testing.T) {
	d, _ := testStore(t)
	ok(t, New(d.SQL(), &memKeys{}).Set(ctx, "a", password))

	lost := &memKeys{}
	v := New(d.SQL(), lost)
	_, err := v.Get(ctx, "a")
	wantErr(t, err, ErrKeyMissing)
	wantErr(t, v.Set(ctx, "a", password), ErrKeyMissing)
	wantErr(t, v.Set(ctx, "b", password), ErrKeyMissing)
	if lost.saves != 0 {
		t.Fatal("a new key was created over existing data")
	}
	// The way out: delete what cannot be read, then start again.
	ok(t, v.Delete(ctx, "a"))
	ok(t, v.Set(ctx, "a", "new"))
	wantValue(t, v, "a", "new")

	wrong := &memKeys{key: bytes.Repeat([]byte{1}, 32)}
	_, err = New(d.SQL(), wrong).Get(ctx, "a")
	wantErr(t, err, ErrUndecryptable)
	for _, n := range []int{0, 16, 31} {
		if New(d.SQL(), &memKeys{key: make([]byte, n)}).Set(ctx, "a", password) == nil {
			t.Errorf("a key of %d bytes was accepted", n)
		}
	}
}

func TestKeychainTrouble(t *testing.T) {
	d, _ := testStore(t)
	locked := errors.New("keychain is locked")
	keys := &memKeys{loadErr: locked}
	v := New(d.SQL(), keys)
	wantErr(t, v.Set(ctx, "a", password), locked)
	if keys.saves != 0 {
		t.Fatal("a key was created while the keychain was locked")
	}
	keys.loadErr = nil // unlocked: the same vault must recover
	ok(t, v.Set(ctx, "a", password))
	wantValue(t, v, "a", password)

	d2, _ := testStore(t)
	if New(d2.SQL(), &memKeys{dropSaves: true}).Set(ctx, "a", password) == nil {
		t.Fatal("a key that was not stored was used")
	}
	var n int
	ok(t, d2.SQL().QueryRow(`SELECT count(*) FROM secrets`).Scan(&n))
	if n != 0 {
		t.Error("a value was written without a stored key")
	}
}

func TestOSKeyStore(t *testing.T) {
	keyring.MockInit()
	d, _ := testStore(t)
	_, err := OSKeyStore().Load()
	wantErr(t, err, core.ErrNotFound)
	ok(t, New(d.SQL(), OSKeyStore()).Set(ctx, "a", password))
	wantValue(t, New(d.SQL(), OSKeyStore()), "a", password)
	if _, err := keyring.Get("NewsDesk", "master-key"); err != nil {
		t.Error(err)
	}

	boom := errors.New("boom")
	keyring.MockInitWithError(boom)
	defer keyring.MockInit()
	_, err = New(d.SQL(), OSKeyStore()).Get(ctx, "a")
	wantErr(t, err, boom)
	if errors.Is(err, ErrKeyMissing) || errors.Is(err, core.ErrNotFound) {
		t.Error("a keychain failure looks like a missing key")
	}
}

func TestDeletingAProfileDeletesItsPassword(t *testing.T) {
	d, _ := testStore(t)
	v := New(d.SQL(), &memKeys{})
	ok(t, d.SaveProfile(ctx, core.Profile{ID: "p", SiteURL: "https://x.test", RestURL: "https://x.test/wp-json/"}))
	ok(t, v.Set(ctx, core.ProfileSecret("p"), password))
	ok(t, v.Set(ctx, core.AISecret, "key"))
	ok(t, d.DeleteProfile(ctx, "p"))
	_, err := v.Get(ctx, core.ProfileSecret("p"))
	wantErr(t, err, core.ErrNotFound)
	s, err := d.GetSettings(ctx)
	ok(t, err)
	if !s.AIKeySet {
		t.Error("the AI key is gone too")
	}
}
