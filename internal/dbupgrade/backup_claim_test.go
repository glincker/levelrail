package dbupgrade

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type claimProbe struct{ seen []error }

func (p *claimProbe) RunBackup(_ context.Context, _, name, _, _, _ string) error {
	_, err := backup.TryMarkRestore(name)
	p.seen = append(p.seen, err)
	return nil
}

func TestPreUpgradeBackupAndARestoreExcludeEachOther(t *testing.T) {
	d := store.DesiredDatabase{Name: "claim-upgrade-db", Engine: store.EnginePostgres}
	probe := &claimProbe{}
	rt := &DockerRuntime{Store: &fakeDockerStore{db: d}, Backups: probe}

	endRestore, err := backup.TryMarkRestore(d.Name)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.RunBackup(context.Background(), "bh_1", d); err == nil || len(probe.seen) != 0 {
		t.Errorf("backup started during a restore: err = %v, runs = %d", err, len(probe.seen))
	}
	endRestore()

	if err := rt.RunBackup(context.Background(), "bh_2", d); err != nil {
		t.Fatal(err)
	}
	if len(probe.seen) != 1 || !errors.Is(probe.seen[0], backup.ErrBackupInProgress) {
		t.Fatalf("restore during the backup: %v, want ErrBackupInProgress", probe.seen)
	}
	end, err := backup.TryMarkRestore(d.Name)
	if err != nil {
		t.Fatalf("still held after the backup: %v", err)
	}
	end()
}
