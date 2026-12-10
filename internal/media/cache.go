package media

import (
	"os"
	"path/filepath"
	"time"
)

// Copies of site pictures are dropped least recently used first once the cache
// is full. Use is tracked in memory and, roughly, in the files' times.

type entry struct {
	size int64
	used time.Time
}

func (l *Library) loadCache() error {
	files, err := filepath.Glob(filepath.Join(l.dir, "*", "cache", "*"))
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, path := range files {
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
			l.cached[path] = &entry{fi.Size(), fi.ModTime()}
			l.size += fi.Size()
		}
	}
	return nil
}

// remember needs l.mu.
func (l *Library) remember(path string, size int64) {
	if filepath.Base(filepath.Dir(path)) != "cache" {
		return
	}
	if old := l.cached[path]; old != nil {
		l.size -= old.size
	}
	l.cached[path] = &entry{size, time.Now()}
	l.size += size
	for l.size > l.limit {
		oldest := ""
		for p, e := range l.cached {
			if p != path && (oldest == "" || e.used.Before(l.cached[oldest].used)) {
				oldest = p
			}
		}
		if oldest == "" {
			return
		}
		if err := os.Remove(oldest); err != nil && !os.IsNotExist(err) {
			l.cached[oldest].used = time.Now() // open elsewhere; try another
			continue
		}
		l.size -= l.cached[oldest].size
		delete(l.cached, oldest)
	}
}

func (l *Library) touch(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.cached[path]
	if e == nil {
		return
	}
	now := time.Now()
	if now.Sub(e.used) > time.Hour { // so that the order survives a restart
		os.Chtimes(path, now, now)
	}
	e.used = now
}
