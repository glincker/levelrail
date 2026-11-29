package pipeline

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ErrStepCacheTooLarge is returned when one entry passes the size bound.
var ErrStepCacheTooLarge = errors.New("pipeline: step cache entry exceeds the size bound")

// StepCacheEntry is one stored cache archive.
type StepCacheEntry struct {
	App       string    `json:"app"`
	Family    string    `json:"family"`
	Key       string    `json:"key"`
	SizeBytes int64     `json:"size_bytes"`
	UpdatedAt time.Time `json:"updated_at"`
}

// StepCacheHit is a lookup result; Exact is false for a restore-key match.
type StepCacheHit struct {
	Entry StepCacheEntry
	Exact bool
}

// StepCacheLimits bound the cache. They are read per call so a runtime
// setting change applies without a restart.
type StepCacheLimits struct {
	MaxBytes int64
	TTL      time.Duration
}

// StepCache is the storage a step cache needs. The disk store below sits in the
// build cache directory and is bounded by the same cache budget.
type StepCache interface {
	Find(app, family, key string, fallbacks []string, ttl time.Duration) (StepCacheHit, bool, error)
	Open(e StepCacheEntry) (io.ReadCloser, error)
	Save(app, family, key string, maxBytes int64, write func(io.Writer) error) (StepCacheEntry, error)
	// Prune drops expired entries, then the oldest ones until the total fits maxBytes.
	Prune(maxBytes int64, ttl time.Duration) error
	List(app string) ([]StepCacheEntry, error)
	Clear(app string) (removed int, freed int64, err error)
}

// DiskStepCache stores entries as <dir>/app-<app>/f-<family>/<key>.tar.gz so an
// app can never reach another app's directory.
type DiskStepCache struct {
	dir string
	now func() time.Time
}

// NewDiskStepCache creates dir if needed.
func NewDiskStepCache(dir string) (*DiskStepCache, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("pipeline: resolve step cache dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("pipeline: create step cache dir: %w", err)
	}
	return &DiskStepCache{dir: abs, now: time.Now}, nil
}

func (c *DiskStepCache) appDir(app string) string {
	return filepath.Join(c.dir, "app-"+sanitizeName(app))
}

func (c *DiskStepCache) entryPath(app, family, key string) string {
	return filepath.Join(c.appDir(app), "f-"+sanitizeName(family), sanitizeName(key)+".tar.gz")
}

func (c *DiskStepCache) entry(app, family, key string, fi os.FileInfo) StepCacheEntry {
	return StepCacheEntry{App: app, Family: family, Key: key, SizeBytes: fi.Size(), UpdatedAt: fi.ModTime()}
}

// Find returns the exact entry, else the newest live entry of a fallback family.
func (c *DiskStepCache) Find(app, family, key string, fallbacks []string, ttl time.Duration) (StepCacheHit, bool, error) {
	live := func(fi os.FileInfo) bool { return ttl <= 0 || c.now().Sub(fi.ModTime()) <= ttl }
	if fi, err := os.Stat(c.entryPath(app, family, key)); err == nil && live(fi) {
		return StepCacheHit{Entry: c.entry(app, family, key, fi), Exact: true}, true, nil
	}
	for _, fam := range fallbacks {
		best, ok := c.newest(app, fam, live)
		if ok {
			return StepCacheHit{Entry: best}, true, nil
		}
	}
	return StepCacheHit{}, false, nil
}

func (c *DiskStepCache) newest(app, family string, live func(os.FileInfo) bool) (StepCacheEntry, bool) {
	dir := filepath.Dir(c.entryPath(app, family, "x"))
	items, err := os.ReadDir(dir)
	if err != nil {
		return StepCacheEntry{}, false
	}
	var best StepCacheEntry
	found := false
	for _, it := range items {
		fi, err := it.Info()
		name := it.Name()
		if err != nil || !strings.HasSuffix(name, ".tar.gz") || !live(fi) {
			continue
		}
		if !found || fi.ModTime().After(best.UpdatedAt) {
			best, found = c.entry(app, family, strings.TrimSuffix(name, ".tar.gz"), fi), true
		}
	}
	return best, found
}

// Open reads an entry and refreshes its age so a used entry outlives idle ones.
func (c *DiskStepCache) Open(e StepCacheEntry) (io.ReadCloser, error) {
	p := c.entryPath(e.App, e.Family, e.Key)
	f, err := os.Open(p) //nolint:gosec // path is built from sanitized names under the cache dir
	if err != nil {
		return nil, fmt.Errorf("pipeline: open step cache entry: %w", err)
	}
	now := c.now()
	_ = os.Chtimes(p, now, now)
	return f, nil
}

// Save writes one entry through a temp file and renames it into place, so a
// failed or oversized write never leaves a partial entry.
func (c *DiskStepCache) Save(app, family, key string, maxBytes int64, write func(io.Writer) error) (StepCacheEntry, error) {
	final := c.entryPath(app, family, key)
	if err := os.MkdirAll(filepath.Dir(final), 0o750); err != nil {
		return StepCacheEntry{}, fmt.Errorf("pipeline: create step cache dir: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(final), ".save-*")
	if err != nil {
		return StepCacheEntry{}, fmt.Errorf("pipeline: create step cache file: %w", err)
	}
	tmp := f.Name()
	lw := &limitedWriter{w: f, max: maxBytes}
	werr := write(lw)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp)
		if errors.Is(werr, ErrStepCacheTooLarge) {
			return StepCacheEntry{}, ErrStepCacheTooLarge
		}
		return StepCacheEntry{}, errors.Join(werr, cerr)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return StepCacheEntry{}, fmt.Errorf("pipeline: store step cache entry: %w", err)
	}
	fi, err := os.Stat(final)
	if err != nil {
		return StepCacheEntry{}, err
	}
	return c.entry(app, family, key, fi), nil
}

type limitedWriter struct {
	w    io.Writer
	max  int64
	size int64
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.max > 0 && l.size+int64(len(p)) > l.max {
		return 0, ErrStepCacheTooLarge
	}
	n, err := l.w.Write(p)
	l.size += int64(n)
	return n, err
}

// List returns an app's entries, newest first.
func (c *DiskStepCache) List(app string) ([]StepCacheEntry, error) {
	return c.walk(c.appDir(app), app)
}

func (c *DiskStepCache) walk(root, app string) ([]StepCacheEntry, error) {
	fams, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pipeline: list step cache: %w", err)
	}
	var out []StepCacheEntry
	for _, fam := range fams {
		if !fam.IsDir() || !strings.HasPrefix(fam.Name(), "f-") {
			continue
		}
		items, err := os.ReadDir(filepath.Join(root, fam.Name()))
		if err != nil {
			continue
		}
		for _, it := range items {
			fi, err := it.Info()
			if err != nil || !strings.HasSuffix(it.Name(), ".tar.gz") {
				continue
			}
			out = append(out, StepCacheEntry{App: app, Family: strings.TrimPrefix(fam.Name(), "f-"), Key: strings.TrimSuffix(it.Name(), ".tar.gz"), SizeBytes: fi.Size(), UpdatedAt: fi.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// Clear removes every entry of one app.
func (c *DiskStepCache) Clear(app string) (int, int64, error) {
	entries, err := c.List(app)
	if err != nil {
		return 0, 0, err
	}
	var freed int64
	for _, e := range entries {
		freed += e.SizeBytes
	}
	if err := os.RemoveAll(c.appDir(app)); err != nil {
		return 0, 0, fmt.Errorf("pipeline: clear step cache: %w", err)
	}
	return len(entries), freed, nil
}

// Prune applies the age bound, then evicts oldest entries until the total fits.
func (c *DiskStepCache) Prune(maxBytes int64, ttl time.Duration) error {
	apps, err := os.ReadDir(c.dir)
	if err != nil {
		return fmt.Errorf("pipeline: prune step cache: %w", err)
	}
	var all []StepCacheEntry
	for _, a := range apps {
		if !a.IsDir() || !strings.HasPrefix(a.Name(), "app-") {
			continue
		}
		name := strings.TrimPrefix(a.Name(), "app-")
		es, _ := c.walk(filepath.Join(c.dir, a.Name()), name)
		all = append(all, es...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].UpdatedAt.Before(all[j].UpdatedAt) })
	var total int64
	for _, e := range all {
		total += e.SizeBytes
	}
	for _, e := range all {
		expired := ttl > 0 && c.now().Sub(e.UpdatedAt) > ttl
		if !expired && (maxBytes <= 0 || total <= maxBytes) {
			continue
		}
		if os.Remove(c.entryPath(e.App, e.Family, e.Key)) == nil {
			total -= e.SizeBytes
		}
	}
	return nil
}
