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
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// DirName is the backup directory's name under the data dir.
const DirName = "control-plane-backups"

const (
	nameLayout      = "20060102T150405Z"
	scheduledSuffix = ".scheduled"
	checksumSuffix  = ".sha256"
	verifiedSuffix  = ".verified"
)

var (
	namePattern     = regexp.MustCompile(`^levelrail-(\d{8}T\d{6}Z)\.db$`)
	checksumPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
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
}

// NewManager returns a Manager storing backups under dataDir/DirName.
func NewManager(db Snapshotter, dataDir string) *Manager {
	return &Manager{db: db, dir: filepath.Join(dataDir, DirName), now: time.Now}
}

// ValidName reports whether name is a well-formed backup file name.
func ValidName(name string) bool { return namePattern.MatchString(name) }

// Create takes a manual snapshot, which is never auto-pruned.
func (m *Manager) Create(ctx context.Context) (Info, error) {
	return m.create(ctx, false)
}

// CreateScheduled takes a snapshot that Prune may later remove.
func (m *Manager) CreateScheduled(ctx context.Context) (Info, error) {
	return m.create(ctx, true)
}

func (m *Manager) create(ctx context.Context, scheduled bool) (Info, error) {
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("create backup dir: %w", err)
	}
	ts := m.now().UTC().Truncate(time.Second)
	var name string
	for i := 0; i < 60; i++ {
		name = "levelrail-" + ts.Format(nameLayout) + ".db"
		if _, err := os.Stat(filepath.Join(m.dir, name)); os.IsNotExist(err) {
			break
		}
		ts = ts.Add(time.Second)
	}
	path := filepath.Join(m.dir, name)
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
	if scheduled {
		if err := os.WriteFile(path+scheduledSuffix, nil, 0o600); err != nil {
			return Info{}, fmt.Errorf("mark backup scheduled: %w", err)
		}
	}
	return Info{Name: name, SizeBytes: size, CreatedAt: ts, SHA256: sum}, nil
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
	for _, suffix := range []string{scheduledSuffix, checksumSuffix, verifiedSuffix} {
		_ = os.Remove(path + suffix)
	}
	return nil
}

// Prune deletes the oldest scheduled backups beyond retain, keeping at least
// one. Manual backups, symlinks and anything outside the backup dir are never
// touched, and it never removes the last backup whose checksum still matches.
func (m *Manager) Prune(retain int) (int, error) {
	if retain < 0 {
		return 0, nil
	}
	if retain < 1 {
		retain = 1
	}
	if !m.dirSafe() {
		return 0, nil
	}
	scheduled, err := sortedScheduled(m)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read backup dir: %w", err)
	}
	if len(scheduled) <= retain {
		return 0, nil
	}
	cut := len(scheduled) - retain
	doomed, kept := scheduled[:cut], scheduled[cut:]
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
		if err := m.Delete(n); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
