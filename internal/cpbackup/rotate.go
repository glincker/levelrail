package cpbackup

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/kit/diskspace"
	"github.com/glincker/levelrail/kit/ticker"
)

// Tuning is the live configuration of the local scheduled backup.
type Tuning struct {
	// Interval 0 means scheduled snapshots are off.
	Interval time.Duration
	Retain   int
	// MinFreeBytes 0 turns the disk guard off.
	MinFreeBytes int64
	// AutomaticRetain 0 leaves automatic snapshots alone.
	AutomaticRetain int
	// Protected names snapshots an unfinished upgrade or restore still needs; an error skips pruning.
	Protected func() ([]string, error)
}

// LocalStatus is the last outcome of the scheduled local backup, for display.
type LocalStatus struct {
	LastOKAt    time.Time `json:"last_ok_at,omitempty"`
	LastSkipAt  time.Time `json:"last_skip_at,omitempty"`
	LastSkip    string    `json:"last_skip,omitempty"`
	LastErrorAt time.Time `json:"last_error_at,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
}

var (
	statusMu    sync.Mutex
	localStatus LocalStatus
)

// LocalBackupStatus returns the last scheduled local backup outcome of this process.
func LocalBackupStatus() LocalStatus {
	statusMu.Lock()
	defer statusMu.Unlock()
	return localStatus
}

func setStatus(f func(*LocalStatus)) {
	statusMu.Lock()
	defer statusMu.Unlock()
	f(&localStatus)
}

// diskFree is swapped in tests.
var diskFree = diskspace.Free

// guardSpace errors when taking a snapshot would leave less than min bytes free.
func (m *Manager) guardSpace(floor int64) error {
	if floor <= 0 {
		return nil
	}
	free, err := diskFree(m.dir)
	if err != nil {
		return nil
	}
	need := floor + m.dbSize()
	if free < need {
		return fmt.Errorf("only %d MB free, need %d MB", free>>20, need>>20)
	}
	return nil
}

// dbSize estimates the next snapshot from the newest existing one.
func (m *Manager) dbSize() int64 {
	names, err := sortedScheduled(m)
	if err != nil || len(names) == 0 {
		return 0
	}
	if fi, err := os.Lstat(filepath.Join(m.dir, names[len(names)-1])); err == nil {
		return fi.Size()
	}
	return 0
}

// RunLive schedules snapshots on the live interval (skipped when disk is low) plus rotation, then returns.
// It re-reads tune every minute on the timer so setting changes apply without a restart.
func (m *Manager) RunLive(ctx context.Context, tune func(context.Context) Tuning, logger *slog.Logger) {
	every := ticker.Safe(time.Minute, ticker.DefaultInterval)
	footprint.After(ctx, every, every, func(ctx context.Context) { m.tick(ctx, tune(ctx), logger) })
}

// rotateAutomatic runs on every tick, so it also applies when scheduled snapshots are off.
func (m *Manager) rotateAutomatic(tn Tuning, logger *slog.Logger) {
	if tn.AutomaticRetain <= 0 {
		return
	}
	var protected []string
	if tn.Protected != nil {
		var err error
		if protected, err = tn.Protected(); err != nil {
			logger.Warn("automatic control plane backups not pruned", slog.String("error", err.Error()))
			return
		}
	}
	if n, err := m.PruneAutomatic(tn.AutomaticRetain, protected); err != nil {
		logger.Error("prune automatic control plane backups failed", slog.String("error", err.Error()))
	} else if n > 0 {
		logger.Info("pruned old automatic control plane backups", slog.Int("removed", n))
	}
}

func (m *Manager) tick(ctx context.Context, tn Tuning, logger *slog.Logger) {
	m.rotateAutomatic(tn, logger)
	if tn.Interval <= 0 {
		return
	}
	now := m.now().UTC()
	if newest, ok, err := m.Newest(); err == nil && ok && now.Sub(newest) < tn.Interval {
		return
	}
	if err := m.guardSpace(tn.MinFreeBytes); err != nil {
		logger.Warn("scheduled control plane backup skipped, low disk", slog.String("reason", err.Error()))
		setStatus(func(s *LocalStatus) { s.LastSkipAt, s.LastSkip = now, err.Error() })
		return
	}
	info, err := m.CreateScheduled(ctx)
	if err != nil {
		logger.Error("scheduled control plane backup failed", slog.String("error", err.Error()))
		setStatus(func(s *LocalStatus) { s.LastErrorAt, s.LastError = now, err.Error() })
		return
	}
	setStatus(func(s *LocalStatus) { s.LastOKAt, s.LastSkip, s.LastError = now, "", "" })
	logger.Info("scheduled control plane backup taken", slog.String("name", info.Name), slog.Int64("size_bytes", info.SizeBytes))
	if n, err := m.Prune(tn.Retain); err != nil {
		logger.Error("prune control plane backups failed", slog.String("error", err.Error()))
	} else if n > 0 {
		logger.Info("pruned old scheduled control plane backups", slog.Int("removed", n))
	}
}

// regular reports whether path is a plain file, not a symlink or directory.
func regular(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular()
}

// verified reports whether the backup file matches its recorded checksum.
func (m *Manager) verified(name string) bool {
	path := filepath.Join(m.dir, name)
	want, err := os.ReadFile(path + checksumSuffix) //nolint:gosec // path built from a validated backup name
	if err != nil || !regular(path) {
		return false
	}
	_, sum, err := m.hash(path)
	return err == nil && sum == strings.TrimSpace(string(want))
}

// dirSafe reports whether the backup dir is a real directory, not a symlink out.
func (m *Manager) dirSafe() bool {
	fi, err := os.Lstat(m.dir)
	return err == nil && fi.IsDir()
}

func sortedScheduled(m *Manager) ([]string, error) {
	return sortedMarked(m, scheduledSuffix)
}

// sortedMarked returns the regular backups carrying marker, oldest first.
func sortedMarked(m *Manager, marker string) ([]string, error) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !ValidName(e.Name()) || !regular(filepath.Join(m.dir, e.Name())) {
			continue
		}
		path := filepath.Join(m.dir, e.Name()+marker)
		if regular(path) || regular(path+pruningSuffix) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// Rotation is a read-only view of the scheduled local rotation for display.
type Rotation struct {
	ScheduledCount int
	// PrunePending is how many scheduled backups the next run would delete.
	PrunePending int
	FreeBytes    int64
	FreeKnown    bool
	// NextRunAt is zero when the schedule is off.
	NextRunAt time.Time
}

// Rotation reports what the scheduler holds and when it acts next, without changing anything.
func (m *Manager) Rotation(retain int, interval time.Duration) Rotation {
	var r Rotation
	if names, err := sortedScheduled(m); err == nil {
		r.ScheduledCount = len(names)
		if retain < 1 {
			retain = 1
		}
		if len(names) > retain {
			r.PrunePending = len(names) - retain
		}
	}
	probe := m.dir
	if _, err := os.Stat(probe); err != nil {
		probe = filepath.Dir(probe)
	}
	if free, err := diskFree(probe); err == nil {
		r.FreeBytes, r.FreeKnown = free, true
	}
	if interval > 0 {
		next := m.now().UTC()
		if newest, ok, err := m.Newest(); err == nil && ok {
			next = newest.Add(interval)
		}
		r.NextRunAt = next
	}
	return r
}
