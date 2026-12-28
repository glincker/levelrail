package backup

import (
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// ErrBackupEmpty refuses a backup that held no files: restoring it would only wipe or create nothing.
var ErrBackupEmpty = errors.New("holds no files, so there is nothing to restore; pick a backup that holds files")

// RefuseEmptyBackup returns an error wrapping ErrBackupEmpty when h is marked empty.
func RefuseEmptyBackup(h store.BackupHistory) error {
	// ref: dd55135662ef
	if !h.Empty {
		return nil
	}
	return fmt.Errorf("backup %q %w", h.ID, ErrBackupEmpty)
}
