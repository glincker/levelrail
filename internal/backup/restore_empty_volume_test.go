package backup

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func emptyBackupStore() *fakeRestoreHistoryStore {
	b := newTestVolumeBackup()
	b.Empty = true
	return &fakeRestoreHistoryStore{
		backups: map[string]store.BackupHistory{"bkh_1": b},
		targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()},
	}
}

func TestRunVolumeRestore_RefusesEmptyBackupBeforeStoppingTheApp(t *testing.T) {
	hs := emptyBackupStore()
	restorer := &fakeVolumeRestorer{}
	rr := &RestoreRunner{Store: hs, Secrets: newTestSecrets(), Downloader: &fakeDownloader{content: "tar-bytes"}, VolumeRestorer: restorer}
	stopped := false
	ctx := WithAppStopper(context.Background(), func(context.Context, string) (func(context.Context) error, error) {
		stopped = true
		return func(context.Context) error { return nil }, nil
	})

	err := rr.RunVolumeRestore(ctx, "rsh_1", "web", "data", "app-web-data", "bkh_1")
	if !errors.Is(err, ErrBackupEmpty) {
		t.Fatalf("err = %v, want ErrBackupEmpty", err)
	}
	if stopped || restorer.gotVolumeName != "" {
		t.Errorf("stopped = %v, restored %q, want nothing touched", stopped, restorer.gotVolumeName)
	}
	if len(hs.finished) != 1 || hs.finished[0].status != store.BackupStatusFailed {
		t.Fatalf("finished = %+v, want one failed row", hs.finished)
	}
}

func TestDownloadAndRestoreVolume_RefusesEmptyBackup(t *testing.T) {
	restorer := &fakeVolumeRestorer{}
	err := downloadAndRestoreVolume(context.Background(), emptyBackupStore(), newTestSecrets(), &fakeDownloader{content: "tar-bytes"}, restorer, nil, "app-web-data", "bkh_1")
	if !errors.Is(err, ErrBackupEmpty) || restorer.gotVolumeName != "" {
		t.Fatalf("err = %v, restored %q, want a refusal", err, restorer.gotVolumeName)
	}
}
