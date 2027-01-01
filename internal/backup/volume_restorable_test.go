package backup

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const testSQLiteDB = "SQLite format 3\x00rows"

type fakeSQLitePathStore struct {
	*fakeRestoreHistoryStore
	path string
}

func (s fakeSQLitePathStore) GetServiceVolumeBackupSchedule(context.Context, string, string) (store.ServiceVolumeBackupConfig, error) {
	return store.ServiceVolumeBackupConfig{SqlitePath: s.path}, nil
}

func TestVolumeRestoreRefusesNonArchiveBeforeWiping(t *testing.T) {
	for name, input := range map[string]string{"sqlite database": testSQLiteDB + strings.Repeat("x", 4096), "empty": "", "junk": "not a tar"} {
		t.Run(name, func(t *testing.T) {
			rt := &fakeSafetyRuntime{}
			err := (&ContainerVolumeRestorer{Runtime: rt}).Restore(WithoutSafetyCopy(context.Background()), "app-web-data", strings.NewReader(input))
			if err == nil || len(rt.scripts) != 0 {
				t.Errorf("Restore() error = %v, scripts run = %q, want a refusal that runs nothing", err, rt.scripts)
			}
		})
	}
}

func TestPITRRestoreRefusesNonArchiveBeforeWiping(t *testing.T) {
	rt := &fakeSafetyRuntime{}
	err := (&ContainerPITRRestorer{Runtime: rt}).Restore(context.Background(), "db-data", strings.NewReader("not a tar"), time.Now(), timelineLatest)
	if err == nil || len(rt.scripts) != 0 {
		t.Errorf("Restore() error = %v, scripts run = %q, want a refusal that runs nothing", err, rt.scripts)
	}
}

func TestSQLiteVolumeRestore(t *testing.T) {
	tests := []struct {
		name, path, content, wantErr string
	}{
		{name: "writes the database file", path: "db/app.db", content: testSQLiteDB},
		{name: "no recorded path", content: testSQLiteDB, wantErr: "nothing was changed"},
		{name: "path escapes the volume", path: "../app.db", content: testSQLiteDB, wantErr: "escapes"},
		{name: "not a database", path: "app.db", content: "junk", wantErr: "nothing was changed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bh := newTestVolumeBackup()
			bh.ObjectKey = "volumes/web/data/20260814T030000Z.db"
			hs := fakeSQLitePathStore{path: tt.path, fakeRestoreHistoryStore: &fakeRestoreHistoryStore{
				backups: map[string]store.BackupHistory{"bkh_1": bh},
				targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()},
			}}
			rt := &fakeSafetyRuntime{}
			rr := &RestoreRunner{Store: hs, Secrets: newTestSecrets(), Downloader: &fakeDownloader{content: tt.content}, VolumeRestorer: &ContainerVolumeRestorer{Runtime: rt}}

			err := rr.RunVolumeRestore(WithoutSafetyCopy(context.Background()), "rsh_1", "web", "data", "app-web-data", "bkh_1")
			ran := strings.Join(rt.scripts, "\n")
			if strings.Contains(ran, wipeVolumeScript) || strings.Contains(ran, "tar -x") {
				t.Fatalf("scripts = %q, a database restore must not wipe or untar", ran)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || len(rt.scripts) != 0 {
					t.Fatalf("error = %v, scripts = %q, want %q and nothing run", err, ran, tt.wantErr)
				}
				return
			}
			if err != nil || !strings.Contains(ran, "db/app.db") || !strings.Contains(ran, "-wal") {
				t.Fatalf("error = %v, scripts = %q, want db/app.db replaced and its journal removed", err, ran)
			}
		})
	}
}
