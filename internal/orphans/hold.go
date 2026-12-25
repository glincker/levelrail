package orphans

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// HoldFilename is the marker a restore leaves in the data directory. It is a file because the
// database it protects against is the one being replaced.
const HoldFilename = "after-restore.json"

const holdVersion = 1

// holdClockSkew covers a server whose clock runs ahead of the control plane's.
const holdClockSkew = time.Hour

// HoldState is where the review after a restore stands.
type HoldState string

// Hold states. HoldNone means no restore left a marker.
const (
	HoldNone       HoldState = ""
	HoldOpen       HoldState = "open"
	HoldClosed     HoldState = "closed"
	HoldUnreadable HoldState = "unreadable"
)

// Restore kinds a marker names.
const (
	HoldKindRestore         = "restore"
	HoldKindRestoreDB       = "restore-db"
	HoldKindStaged          = "staged-restore"
	HoldKindRebuild         = "rebuild"
	HoldKindRollback        = "rollback"
	HoldKindUpgradeRollback = "upgrade-rollback"
	HoldKindUnknown         = "unknown"
)

// ErrNoHold means no restore left a marker, so there is nothing to decide.
var ErrNoHold = errors.New("no restore is waiting for a review")

// KeptItem is one resource a person decided to keep. The reaper never removes it.
type KeptItem struct {
	Kind   Kind      `json:"kind"`
	NodeID string    `json:"node_id"`
	Name   string    `json:"name"`
	ID     string    `json:"id,omitempty"`
	KeptAt time.Time `json:"kept_at"`
	KeptBy string    `json:"kept_by,omitempty"`
}

// matches ignores the ID: a kept container that was created again is still the kept one.
func (k KeptItem) matches(o Orphan) bool {
	// ref: 479e23acb95b
	return k.Kind == o.Kind && k.NodeID == o.NodeID && k.Name == o.Name
}

// Hold is the marker's content.
type Hold struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	// BackupAt is nil when the time of the backup is not known.
	BackupAt   *time.Time `json:"backup_at,omitempty"`
	RestoredAt time.Time  `json:"restored_at"`
	ClosedAt   *time.Time `json:"closed_at,omitempty"`
	ClosedBy   string     `json:"closed_by,omitempty"`
	// ReviewedNodes are the servers whose containers were listed when the review was closed.
	ReviewedNodes []string   `json:"reviewed_nodes,omitempty"`
	Kept          []KeptItem `json:"kept,omitempty"`
}

// HoldStore reads and writes the marker of one data directory.
type HoldStore struct {
	path string
	mu   sync.Mutex
}

// NewHoldStore returns the store for the marker in dataDir.
func NewHoldStore(dataDir string) *HoldStore {
	return &HoldStore{path: filepath.Join(dataDir, HoldFilename)}
}

// Read returns the marker, or nil when there is none. Any other problem is an error, which callers treat as held.
func (s *HoldStore) Read() (*Hold, error) {
	raw, err := os.ReadFile(s.path) //nolint:gosec // fixed filename under the operator data dir
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read restore marker: %w", err)
	}
	var h Hold
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, fmt.Errorf("parse restore marker: %w", err)
	}
	if h.Version != holdVersion || h.RestoredAt.IsZero() {
		return nil, fmt.Errorf("restore marker has an unknown format (version %d)", h.Version)
	}
	return &h, nil
}

func (s *HoldStore) write(h *Hold) error {
	raw, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return fmt.Errorf("encode restore marker: %w", err)
	}
	return s.writeRaw(raw)
}

// writeRaw replaces the marker in one rename and syncs it, so a crash leaves the old or the new one.
func (s *HoldStore) writeRaw(raw []byte) error {
	dir := filepath.Dir(s.path)
	f, err := os.CreateTemp(dir, ".after-restore-*.tmp")
	if err != nil {
		return fmt.Errorf("write restore marker: %w", err)
	}
	tmp := f.Name()
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(tmp, s.path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write restore marker: %w", err)
	}
	d, err := os.Open(dir) //nolint:gosec // operator-controlled data dir
	if err != nil {
		return fmt.Errorf("sync restore marker: %w", err)
	}
	err = errors.Join(d.Sync(), d.Close())
	if err != nil {
		return fmt.Errorf("sync restore marker: %w", err)
	}
	return nil
}

// OpenHold marks a restore before the restored database goes live. The returned undo puts the
// earlier marker back and is only for a restore that left the old database in place.
func OpenHold(dataDir, kind string, backupAt *time.Time, now time.Time) (undo func() error, err error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil { //nolint:gosec // operator-controlled data dir
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	s := NewHoldStore(dataDir)
	before, readErr := os.ReadFile(s.path) //nolint:gosec // fixed filename under the operator data dir
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read restore marker: %w", readErr)
	}
	h := &Hold{Version: holdVersion, Kind: kind, RestoredAt: now.UTC()}
	if backupAt != nil && !backupAt.IsZero() {
		at := backupAt.UTC()
		h.BackupAt = &at
	}
	if prev, err := s.Read(); err == nil && prev != nil {
		h.Kept = prev.Kept
		// A second restore before anyone decided must not hide what the first one left unknown.
		if prev.ClosedAt == nil && prev.BackupAt != nil && (h.BackupAt == nil || prev.BackupAt.Before(*h.BackupAt)) {
			h.BackupAt = prev.BackupAt
		}
	}
	if err := s.write(h); err != nil {
		return nil, err
	}
	return func() error {
		if errors.Is(readErr, os.ErrNotExist) {
			return os.Remove(s.path)
		}
		return s.writeRaw(before)
	}, nil
}

// update changes the marker. An unreadable one is replaced by an open one, so a decision can be
// saved while everything else stays held.
func (s *HoldStore) update(now time.Time, change func(*Hold)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, err := s.Read()
	if err != nil {
		h = &Hold{Version: holdVersion, Kind: HoldKindUnknown, RestoredAt: now.UTC()}
	}
	if h == nil {
		return ErrNoHold
	}
	change(h)
	return s.write(h)
}

// holdView is the marker as one pass sees it.
type holdView struct {
	hold *Hold
	err  error
}

func (r *Reaper) loadHold() holdView {
	if r.Hold == nil {
		return holdView{}
	}
	h, err := r.Hold.Read()
	return holdView{hold: h, err: err}
}

func (v holdView) state() HoldState {
	switch {
	case v.err != nil:
		return HoldUnreadable
	case v.hold == nil:
		return HoldNone
	case v.hold.ClosedAt == nil:
		return HoldOpen
	}
	return HoldClosed
}

// halted says why nothing may be removed, empty when removal is allowed.
func (v holdView) halted() string {
	switch v.state() {
	case HoldUnreadable:
		// Everybody who can read a report sees this text, so the error with its path is only logged.
		return "the marker of a restore cannot be read, so nothing is removed until somebody reviews the containers"
	case HoldOpen:
		return "the database was restored from a backup, so nothing is removed until somebody reviews what that backup does not know"
	}
	return ""
}

func (v holdView) kept(o Orphan) (KeptItem, bool) {
	if v.hold != nil {
		for _, k := range v.hold.Kept {
			if k.matches(o) {
				return k, true
			}
		}
	}
	return KeptItem{}, false
}

// skip is why the reaper must leave o alone because of a restore, empty when it need not.
func (v holdView) skip(o Orphan) string {
	if v.state() == HoldNone {
		return ""
	}
	if _, ok := v.kept(o); ok {
		return SkipKept
	}
	if v.state() != HoldClosed {
		return SkipAfterRestore
	}
	if o.Kind != KindContainer {
		return ""
	}
	for _, id := range v.hold.ReviewedNodes {
		if id == o.NodeID {
			return ""
		}
	}
	// A server that joins later can bring containers no review ever listed.
	if o.CreatedAt == nil || o.CreatedAt.Before(v.hold.RestoredAt.Add(holdClockSkew)) {
		return SkipNotReviewed
	}
	return ""
}

// graceStart restarts the grace period when a review was closed: a restored database can carry old sightings.
func (v holdView) graceStart(first time.Time) time.Time {
	if v.hold != nil && v.hold.ClosedAt != nil && first.Before(*v.hold.ClosedAt) {
		return *v.hold.ClosedAt
	}
	return first
}
