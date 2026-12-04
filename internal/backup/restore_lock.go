package backup

import (
	"context"
	"errors"
	"sync"
)

// ErrRestoreInProgress means another restore holds this database.
var ErrRestoreInProgress = errors.New("backup: another restore of this database is already running, retry when it finishes")

var (
	restoreMu    sync.Mutex
	restoringNow = map[string]bool{}
)

type restoreHeldKey struct{ container string }

// LockRestore try-locks one database container for a whole restore. The returned
// context carries the hold, so nested restore steps do not lock again.
func LockRestore(ctx context.Context, containerName string) (context.Context, func(), error) {
	// ref: 795599b58654
	key := restoreHeldKey{containerName}
	if ctx.Value(key) != nil {
		return ctx, func() {}, nil
	}
	restoreMu.Lock()
	defer restoreMu.Unlock()
	if restoringNow[containerName] {
		return ctx, nil, ErrRestoreInProgress
	}
	restoringNow[containerName] = true
	var once sync.Once
	release := func() {
		once.Do(func() {
			restoreMu.Lock()
			defer restoreMu.Unlock()
			delete(restoringNow, containerName)
		})
	}
	return context.WithValue(ctx, key, true), release, nil
}
