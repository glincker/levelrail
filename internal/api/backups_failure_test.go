package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBackupHistoryResourceFailureFields(t *testing.T) {
	failed := toBackupHistoryResource(store.BackupHistory{Status: store.BackupStatusFailed, Error: "no space left on device"})
	if failed.FailureKind != "disk_space" || failed.Guidance == "" {
		t.Errorf("failed = %q %q, want disk_space with guidance", failed.FailureKind, failed.Guidance)
	}
	ok := toBackupHistoryResource(store.BackupHistory{Status: "succeeded"})
	if ok.FailureKind != "" || ok.Guidance != "" {
		t.Errorf("succeeded = %q %q, want empty", ok.FailureKind, ok.Guidance)
	}
}
