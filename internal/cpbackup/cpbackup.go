// Package cpbackup manages control plane self-backups: verified SQLite
// snapshots kept in a directory under the data dir.
package cpbackup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// DirName is the backup directory's name under the data dir.
const DirName = "control-plane-backups"

const (
	nameLayout      = "20060102T150405Z"
	scheduledSuffix = ".scheduled"
	automaticSuffix = ".automatic"
	checksumSuffix  = ".sha256"
	verifiedSuffix  = ".verified"
	// claimSuffix reserves a name while its snapshot is written.
	claimSuffix = ".claim"
	// pruningSuffix is appended to a class marker once a prune has taken the backup.
	pruningSuffix = ".pruning"
)

var (
	namePattern     = regexp.MustCompile(`^levelrail-(\d{8}T\d{6}Z)\.db$`)
	checksumPattern = lazyre.New(`^[0-9a-f]{64}$`)
)

var (
	// ErrInvalidName means the name does not match the backup file pattern.
	ErrInvalidName = errors.New("invalid backup name")
	// ErrNotFound means no backup with that name exists.
	ErrNotFound = errors.New("backup not found")
)

// Info describes one backup.
type Info struct {
	Name      string    `json:"name"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
	SHA256    string    `json:"sha256"`
	// VerifiedAt and VerifiedOK describe the last verification, if any.
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
	VerifiedOK *bool      `json:"verified_ok,omitempty"`
	// Automatic marks a safety snapshot nobody asked for (upgrade, restore).
	Automatic bool `json:"-"`
	// Scheduled marks a snapshot the periodic local job took.
	Scheduled bool `json:"-"`
}

// Snapshotter is the slice of *store.DB the manager needs.
type Snapshotter interface {
	SnapshotTo(ctx context.Context, dest string) (int64, string, error)
}

// Manager creates, lists, and prunes backups in one directory.
type Manager struct {
	db  Snapshotter
	dir string
	now func() time.Time
	// hash is swapped in tests.
	hash func(path string) (int64, string, error)

	mu sync.Mutex
	// idle remembers, per class marker, the file set a prune found nothing to remove in.
	idle map[string]string
}

// NewManager returns a Manager storing backups under dataDir/DirName.
func NewManager(db Snapshotter, dataDir string) *Manager {
	return &Manager{db: db, dir: filepath.Join(dataDir, DirName), now: time.Now, hash: store.FileSHA256, idle: map[string]string{}}
}

// ValidName reports whether name is a well-formed backup file name.
func ValidName(name string) bool { return namePattern.MatchString(name) }

// Create takes a manual snapshot, which is never auto-pruned.
func (m *Manager) Create(ctx context.Context) (Info, error) {
	return m.create(ctx, "")
}

// CreateScheduled takes a snapshot that Prune may later remove.
func (m *Manager) CreateScheduled(ctx context.Context) (Info, error) {
	return m.create(ctx, scheduledSuffix)
}

// CreateAutomatic takes a safety snapshot nobody asked for by name, which PruneAutomatic may later remove.
func (m *Manager) CreateAutomatic(ctx context.Context) (Info, error) {
	return m.create(ctx, automaticSuffix)
}

func (m *Manager) create(ctx context.Context, marker string) (Info, error) {
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("create backup dir: %w", err)
	}
	name, ts, err := m.claimName()
	if err != nil {
		return Info{}, err
	}
	path := filepath.Join(m.dir, name)
	defer func() { _ = os.Remove(path + claimSuffix) }()
	size, sum, err := m.db.SnapshotTo(ctx, path)
	if err != nil {
		return Info{}, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return Info{}, fmt.Errorf("chmod backup: %w", err)
	}
	if err := os.WriteFile(path+checksumSuffix, []byte(sum), 0o600); err != nil {
		return Info{}, fmt.Errorf("record backup checksum: %w", err)
	}
	if marker != "" {
		if err := os.WriteFile(path+marker, nil, 0o600); err != nil {
			return Info{}, fmt.Errorf("mark backup %s: %w", strings.TrimPrefix(marker, "."), err)
		}
	}
	return Info{Name: name, SizeBytes: size, CreatedAt: ts, SHA256: sum}, nil
}

// claimName reserves the first free per second name, so two processes cannot write the same backup.
func (m *Manager) claimName() (string, time.Time, error) {
	ts := m.now().UTC().Truncate(time.Second)
	for range 60 {
		name := "levelrail-" + ts.Format(nameLayout) + ".db"
		path := filepath.Join(m.dir, name)
		f, err := os.OpenFile(path+claimSuffix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // generated backup name
		switch {
		case os.IsExist(err):
		case err != nil:
			return "", time.Time{}, fmt.Errorf("claim backup name: %w", err)
		default:
			_ = f.Close()
			if _, serr := os.Lstat(path); os.IsNotExist(serr) {
				return name, ts, nil
			}
			_ = os.Remove(path + claimSuffix)
		}
		ts = ts.Add(time.Second)
	}
	return "", time.Time{}, errors.New("no free backup name")
}

// List returns every backup, newest first, with the checksum recorded at creation.
func (m *Manager) List() ([]Info, error) {
	entries, err := os.ReadDir(m.dir)
	if os.IsNotExist(err) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read backup dir: %w", err)
	}
	out := []Info{}
	for _, e := range entries {
		if e.IsDir() || !ValidName(e.Name()) {
			continue
		}
		info, err := m.listed(e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// Newest returns the creation time of the most recent backup, read from file
// names alone (no checksumming), and false when there is none.
func (m *Manager) Newest() (time.Time, bool, error) {
	entries, err := os.ReadDir(m.dir)
	if os.IsNotExist(err) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("read backup dir: %w", err)
	}
	var newest time.Time
	for _, e := range entries {
		match := namePattern.FindStringSubmatch(e.Name())
		if e.IsDir() || match == nil {
			continue
		}
		ts, err := time.Parse(nameLayout, match[1])
		if err != nil {
			continue
		}
		if ts.After(newest) {
			newest = ts
		}
	}
	return newest.UTC(), !newest.IsZero(), nil
}

func (m *Manager) stat(name string) (Info, error) {
	size, sum, err := store.FileSHA256(filepath.Join(m.dir, name))
	if err != nil {
		return Info{}, err
	}
	return m.describe(name, size, sum)
}

// listed skips hashing: dashboard requests list backups, and re-reading gigabytes there stalls them.
func (m *Manager) listed(name string) (Info, error) {
	path := filepath.Join(m.dir, name)
	raw, err := os.ReadFile(path + checksumSuffix) //nolint:gosec // name matched namePattern
	if err != nil {
		return m.stat(name)
	}
	sum := strings.TrimSpace(string(raw))
	if !checksumPattern.MatchString(sum) {
		return m.stat(name)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return Info{}, fmt.Errorf("stat backup: %w", err)
	}
	return m.describe(name, fi.Size(), sum)
}

func (m *Manager) describe(name string, size int64, sum string) (Info, error) {
	created, err := time.Parse(nameLayout, namePattern.FindStringSubmatch(name)[1])
	if err != nil {
		return Info{}, fmt.Errorf("parse backup name %q: %w", name, err)
	}
	info := Info{Name: name, SizeBytes: size, CreatedAt: created.UTC(), SHA256: sum}
	marked := func(suffix string) bool {
		marker := filepath.Join(m.dir, name) + suffix
		return regular(marker) || regular(marker+pruningSuffix)
	}
	info.Automatic, info.Scheduled = marked(automaticSuffix), marked(scheduledSuffix)
	if rec, ok := m.readVerification(name); ok {
		info.VerifiedAt, info.VerifiedOK = &rec.VerifiedAt, &rec.OK
	}
	return info, nil
}

// Open returns the backup file for reading.
func (m *Manager) Open(name string) (*os.File, Info, error) {
	if !ValidName(name) {
		return nil, Info{}, ErrInvalidName
	}
	f, err := os.Open(filepath.Join(m.dir, name)) //nolint:gosec // name validated against namePattern
	if os.IsNotExist(err) {
		return nil, Info{}, ErrNotFound
	}
	if err != nil {
		return nil, Info{}, fmt.Errorf("open backup: %w", err)
	}
	info, err := m.stat(name)
	if err != nil {
		_ = f.Close()
		return nil, Info{}, err
	}
	return f, info, nil
}

// Delete removes one backup.
func (m *Manager) Delete(name string) error {
	if !ValidName(name) {
		return ErrInvalidName
	}
	path := filepath.Join(m.dir, name)
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return ErrNotFound
		}
		return fmt.Errorf("delete backup: %w", err)
	}
	for _, suffix := range []string{scheduledSuffix, automaticSuffix, scheduledSuffix + pruningSuffix, automaticSuffix + pruningSuffix, checksumSuffix, verifiedSuffix} {
		_ = os.Remove(path + suffix)
	}
	return nil
}

// Keep turns a backup into a manual one, for a snapshot an operator chose to restore from.
// It fails when a prune in another process already took the backup.
func (m *Manager) Keep(name string) error {
	if !ValidName(name) {
		return ErrInvalidName
	}
	path := filepath.Join(m.dir, name)
	for _, marker := range []string{scheduledSuffix, automaticSuffix} {
		err := os.Remove(path + marker)
		if err == nil {
			continue
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("keep backup: %w", err)
		}
		if regular(path + marker + pruningSuffix) {
			return fmt.Errorf("keep backup %s: it is being pruned: %w", name, ErrNotFound)
		}
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return ErrNotFound
	}
	return nil
}

// claimForPrune takes a backup by renaming its marker, which loses to a concurrent Keep.
func (m *Manager) claimForPrune(name, marker string) (bool, error) {
	path := filepath.Join(m.dir, name) + marker
	err := os.Rename(path, path+pruningSuffix)
	if os.IsNotExist(err) {
		// A claim left by a prune that stopped half way is still ours to finish.
		return regular(path + pruningSuffix), nil
	}
	if err != nil {
		return false, fmt.Errorf("claim backup for pruning: %w", err)
	}
	return true, nil
}

// Prune deletes the oldest scheduled backups beyond retain, keeping at least
// one. Manual backups, symlinks and anything outside the backup dir are never
// touched, and it never removes the last backup whose checksum still matches.
func (m *Manager) Prune(retain int) (int, error) {
	return m.prune(scheduledSuffix, retain, nil)
}

// PruneAutomatic applies Prune's rules to automatic snapshots, also sparing the protected names.
func (m *Manager) PruneAutomatic(retain int, protected []string) (int, error) {
	return m.prune(automaticSuffix, retain, protected)
}

func (m *Manager) prune(marker string, retain int, protected []string) (int, error) {
	if retain < 0 {
		return 0, nil
	}
	if retain < 1 {
		retain = 1
	}
	if !m.dirSafe() {
		return 0, nil
	}
	names, err := sortedMarked(m, marker)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read backup dir: %w", err)
	}
	if len(names) <= retain {
		return 0, nil
	}
	cut := len(names) - retain
	kept := names[cut:]
	doomed := slices.DeleteFunc(slices.Clone(names[:cut]), func(n string) bool { return slices.Contains(protected, n) })
	if len(doomed) == 0 {
		return 0, nil
	}
	state := m.fileState(names, retain, protected)
	if m.idleSeen(marker, state) {
		return 0, nil
	}
	removed, err := m.remove(marker, doomed, kept)
	if err == nil && removed == 0 {
		// Nothing can change until the files do, so do not rehash them every tick.
		m.mu.Lock()
		m.idle[marker] = state
		m.mu.Unlock()
	}
	return removed, err
}

func (m *Manager) idleSeen(marker, state string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.idle[marker] == state
}

// fileState fingerprints what a prune decides on, without reading any backup.
func (m *Manager) fileState(names []string, retain int, protected []string) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "%d %q", retain, protected)
	for _, n := range names {
		for _, suffix := range []string{"", checksumSuffix} {
			if fi, err := os.Lstat(filepath.Join(m.dir, n) + suffix); err == nil {
				_, _ = fmt.Fprintf(&b, "|%s%s %d %d", n, suffix, fi.Size(), fi.ModTime().UnixNano())
			}
		}
	}
	return b.String()
}

func (m *Manager) remove(marker string, doomed, kept []string) (int, error) {
	good := false
	for _, n := range kept {
		if m.verified(n) {
			good = true
			break
		}
	}
	if !good {
		// Spare the newest older backup that still verifies; with none, delete nothing.
		spare := -1
		for i := len(doomed) - 1; i >= 0; i-- {
			if m.verified(doomed[i]) {
				spare = i
				break
			}
		}
		if spare < 0 {
			return 0, nil
		}
		doomed = append(doomed[:spare:spare], doomed[spare+1:]...)
	}
	removed := 0
	for _, n := range doomed {
		ours, err := m.claimForPrune(n, marker)
		if err != nil {
			return removed, err
		}
		if !ours {
			continue
		}
		if err := m.Delete(n); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
