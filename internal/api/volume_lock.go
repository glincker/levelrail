package api

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/storageinv"
)

// volumeLock is the database volume lock every non-database delete path asks
// first, except the two operator confirmed orphan routes (databaseVolumeOwners). The db- name rule is the only signal available from a bare name, and
// it needs no lookup, so there is nothing to fail open. An app volume is looked up in the held apps, see keepFilesVolumeLock.
func (rt *Router) volumeLock(name string) (bool, string) {
	if locked, why := storageinv.IsProtectedVolumeName(name); locked {
		return true, why
	}
	if locked, why := rt.unfinishedRestoreLock(name); locked {
		return true, why
	}
	return rt.keepFilesVolumeLock(name)
}

const heldVolumeLookupTimeout = 5 * time.Second

// keepFilesVolumeLock keeps the volumes of an unfinished file copy: they can hold the only copy, and no app mounts
// them yet, so they read as orphaned. Not knowing counts as locked.
func (rt *Router) keepFilesVolumeLock(name string) (bool, string) {
	held, ok := rt.apps.(interface {
		ListKeepFilesVolumes(ctx context.Context) ([]string, error)
	})
	if !ok || !strings.HasPrefix(name, "app-") {
		return false, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), heldVolumeLookupTimeout)
	defer cancel()
	volumes, err := held.ListKeepFilesVolumes(ctx)
	if err != nil {
		return true, "it could not be checked whether files of an app are being copied to it, try again"
	}
	if slices.Contains(volumes, name) {
		return true, "files of an app are being moved to it, finish that in the app under Config, Volumes first"
	}
	return false, ""
}

// installJanitorVolumeLock points the janitor's volume stage at the same lock
// the API delete paths use, since janitor cannot import api.
func (rt *Router) installJanitorVolumeLock() {
	janitor.SetVolumeProtector(func(name string) (bool, string) {
		return rt.volumeLock(name)
	})
}
