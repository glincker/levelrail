package backup

import (
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// LocalStatus is the last local disk backup outcome of this process, for display.
type LocalStatus struct {
	LastOKAt   time.Time `json:"last_ok_at,omitempty"`
	LastSkipAt time.Time `json:"last_skip_at,omitempty"`
	LastSkip   string    `json:"last_skip,omitempty"`
}

var (
	localStatusMu sync.Mutex
	localStatus   LocalStatus
)

// LastLocalStatus returns the last local disk write outcome.
func LastLocalStatus() LocalStatus {
	localStatusMu.Lock()
	defer localStatusMu.Unlock()
	return localStatus
}

var localMinFreeMB atomic.Pointer[func() int]

// SetLocalMinFreeSource makes the live setting the free-space floor for local targets, in MB.
func SetLocalMinFreeSource(f func() int) { localMinFreeMB.Store(&f) }

// localSpaceFloor is the live floor in bytes, or 0 to fall back to the shared env floor.
func localSpaceFloor() int64 {
	if f := localMinFreeMB.Load(); f != nil {
		if mb := (*f)(); mb > 0 {
			return int64(mb) * 1024 * 1024
		}
	}
	return 0
}

// guardLocalSpace refuses a local write that would leave the disk under the floor, and records why.
func guardLocalSpace(dir string) error {
	floor := localSpaceFloor()
	if floor == 0 {
		err := checkDiskSpace(dir)
		recordLocal(err)
		return err
	}
	free, err := diskFreeFunc(dir)
	if err != nil || free >= floor {
		recordLocal(nil)
		return nil
	}
	skip := fmt.Errorf("backup: local backup skipped, only %d MB free at %q, need %d MB (setting backup.local_min_free_mb)", free>>20, dir, floor>>20)
	recordLocal(skip)
	return skip
}

func recordLocal(err error) {
	localStatusMu.Lock()
	defer localStatusMu.Unlock()
	if err != nil {
		localStatus.LastSkipAt, localStatus.LastSkip = time.Now().UTC(), err.Error()
		slog.Warn("backup: local backup skipped, low disk", slog.String("reason", err.Error()))
		return
	}
	localStatus.LastOKAt, localStatus.LastSkip = time.Now().UTC(), ""
}
