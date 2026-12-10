package desktop

import (
	"context"
	"errors"
	"os"
	"time"
)

// ErrLocked means another process holds the lock.
var ErrLocked = errors.New("locked by another process")

// Lock is an OS file lock. The OS releases it when the process ends, however it
// ends, so unlike a pid file it cannot go stale. The file itself is never deleted:
// removing it would let two processes lock different files with the same name.
type Lock struct{ f *os.File }

// TryLock takes the lock or returns ErrLocked at once.
func TryLock(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{f}, nil
}

// WaitLock retries until the lock is free or ctx ends, then returns ErrLocked.
func WaitLock(ctx context.Context, path string) (*Lock, error) {
	for {
		l, err := TryLock(path)
		if !errors.Is(err, ErrLocked) {
			return l, err
		}
		select {
		case <-ctx.Done():
			return nil, ErrLocked
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Held reports whether another process holds the lock.
func Held(path string) (bool, error) {
	l, err := TryLock(path)
	if errors.Is(err, ErrLocked) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, l.Release()
}

func (l *Lock) Release() error { return l.f.Close() }
