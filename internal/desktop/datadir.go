// Package desktop holds what differs between operating systems: the data
// folder, instance lock, browser, background process, dialogs and login item.
package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// HomeEnv overrides the data folder.
const HomeEnv = "NEWSDESK_HOME"

// DataDir returns the data folder, creating it as private to the user.
func DataDir() (string, error) {
	dir := os.Getenv(HomeEnv)
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".newsdesk")
	}
	// Absolute, because the background service runs in another directory.
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", err
		}
	}
	if strings.HasPrefix(filepath.Base(dir), ".") {
		_ = hide(dir) // cosmetic
	}
	return dir, nil
}

// WriteFileAtomic replaces path so that readers see the old or the new content, never a part.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails after the rename, which is fine
	if err := f.Chmod(perm); err != nil && !isWindows {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
