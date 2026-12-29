package backup

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBackupClaimAndRestoreMarkExcludeEachOther(t *testing.T) {
	const name = "claim-db"
	first, ok := TryClaimBackup(name)
	if !ok {
		t.Fatal("claim on an idle database refused")
	}
	second := claimBackup(name)
	first()
	first() // a second release must not drop the other backup's claim
	if _, err := TryMarkRestore(name); !errors.Is(err, ErrBackupInProgress) {
		t.Fatalf("restore during a backup: err = %v, want ErrBackupInProgress", err)
	}
	second()
	endRestore, err := TryMarkRestore(name)
	if err != nil {
		t.Fatalf("restore on an idle database: %v", err)
	}
	if _, ok := TryClaimBackup(name); ok {
		t.Error("backup claimed during a restore")
	}
	if _, err := TryMarkRestore(name); !errors.Is(err, ErrImportInProgress) {
		t.Errorf("second restore: err = %v, want ErrImportInProgress", err)
	}
	claimBackup(name)() // the restore's own safety backup
	endRestore()
	release, ok := TryClaimBackup(name)
	if !ok {
		t.Fatal("claim refused after the restore ended")
	}
	release()
}

type restoreProbeDumper struct {
	t    *testing.T
	name string
}

func (d restoreProbeDumper) check() (io.ReadCloser, error) {
	if _, err := TryMarkRestore(d.name); !errors.Is(err, ErrBackupInProgress) {
		d.t.Errorf("restore while the backup runs: err = %v, want ErrBackupInProgress", err)
	}
	return io.NopCloser(strings.NewReader("bytes")), nil
}

func (d restoreProbeDumper) Dump(context.Context, string, string) (io.ReadCloser, error) {
	return d.check()
}

func (d restoreProbeDumper) BaseBackup(context.Context, string) (io.ReadCloser, error) {
	return d.check()
}

func TestRunningBackupsHoldOffRestores(t *testing.T) {
	const name = "held-db"
	probe := restoreProbeDumper{t: t, name: name}
	targets := map[string]store.BackupTarget{"bkt_test": newTestTarget()}
	dump := &Runner{Store: &fakeHistoryStore{targets: targets}, Secrets: newTestSecrets(), Dumper: probe, Uploader: &fakeUploader{}}
	base := &BaseBackupRunner{Store: &fakeBaseBackupHistoryStore{targets: targets}, Secrets: stubSecrets{}, BaseBackuper: probe, Uploader: &fakeUploader{}}
	for kind, run := range map[string]func() error{
		"dump": func() error {
			return dump.RunBackup(context.Background(), "bkh_1", name, store.EnginePostgres, "db-held", "bkt_test")
		},
		"base backup": func() error {
			return base.RunBaseBackup(context.Background(), "bbh_1", name, "db-held", "bkt_test")
		},
	} {
		if err := run(); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		done, err := TryMarkRestore(name)
		if err != nil {
			t.Fatalf("restore after the %s ended: %v", kind, err)
		}
		done()
	}
}
