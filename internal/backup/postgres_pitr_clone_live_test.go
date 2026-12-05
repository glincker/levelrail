package backup

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type liveCloneStore struct{ cloneFakeStore }

func (s *liveCloneStore) GetBaseBackupHistory(context.Context, string) (store.BaseBackupHistory, error) {
	return store.BaseBackupHistory{ID: "b1", DatabaseName: "leveltest", TargetID: "t1", Status: store.BackupStatusSucceeded, FinishedAt: "2026-01-01T00:00:00Z"}, nil
}

func (s *liveCloneStore) UpdateDatabaseSuspended(_ context.Context, _ string, v bool) error {
	s.rt.suspends["copy"] = v
	return nil
}

type liveCloneDownloader struct{ tar []byte }

func (d liveCloneDownloader) Download(context.Context, Destination, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(d.tar)), nil
}

// The clone must stop before the marker, answer to its own name and password,
// and leave the source running with both markers.
func TestPostgresPITRClone_Live(t *testing.T) {
	rt := liveRuntime(t)
	ctx := context.Background()
	suffix, err := randomHelperSuffix()
	if err != nil {
		t.Fatalf("suffix: %v", err)
	}
	src := "levelrail-test-clonesrc-" + suffix
	srcData, srcWAL := src+"-data", src+"-wal"
	newName := "ltclone" + suffix
	clone := "levelrail-test-" + newName
	removeVolumeAfterTest(t, rt, srcData, srcWAL, "db-"+newName+"-data")
	t.Cleanup(func() {
		removeContainerIfExists(context.Background(), t, rt, clone)
		removeContainerIfExists(context.Background(), t, rt, src)
	})

	createAndStartPITRContainer(ctx, t, rt, src, srcData, srcWAL)
	waitReady(ctx, t, rt, src, []string{"psql", "-U", "leveltest", "-d", "leveltest", "-c", "SELECT 1"}, 30*time.Second)
	fixWALArchivePermissions(ctx, t, rt, src)
	runSQL(ctx, t, rt, src, `CREATE TABLE probe (val text); INSERT INTO probe VALUES ('before');`)
	stream, err := (&ContainerBaseBackuper{Runtime: rt}).BaseBackup(ctx, src)
	if err != nil {
		t.Fatalf("BaseBackup() error = %v", err)
	}
	tarBytes, err := io.ReadAll(stream)
	_ = stream.Close()
	if err != nil {
		t.Fatalf("read base backup: %v", err)
	}
	target, err := RecoverableWindowEnd(ctx, rt, src)
	if err != nil {
		t.Fatalf("window end: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	runSQL(ctx, t, rt, src, `INSERT INTO probe VALUES ('after');`)
	if _, err := RecoverableWindowEnd(ctx, rt, src); err != nil {
		t.Fatalf("window end: %v", err)
	}

	fake := &cloneFakeRuntime{suspends: map[string]bool{}}
	r := &PITRRunner{
		Store: &liveCloneStore{cloneFakeStore{rt: fake}}, Secrets: cloneFakeSecrets{},
		Downloader: liveCloneDownloader{tarBytes}, Runtime: rt,
		WALVolume:      func(string) string { return srcWAL },
		StartupTimeout: 30 * time.Second, PromoteTimeout: 90 * time.Second,
	}
	started := false
	r.Nudge = func() {
		if started || fake.suspends["copy"] {
			return
		}
		started = true
		id, err := rt.Create(ctx, docker.ContainerSpec{
			Name: clone, Image: "postgres:16-alpine",
			Env:     map[string]string{"POSTGRES_USER": newName, "POSTGRES_PASSWORD": "clone-test-only"},
			Volumes: []docker.VolumeMount{{Name: "db-" + newName + "-data", ContainerPath: "/var/lib/postgresql/data"}},
		})
		if err != nil {
			t.Errorf("create clone: %v", err)
			return
		}
		if err := rt.Start(ctx, id); err != nil {
			t.Errorf("start clone: %v", err)
		}
	}
	if err := r.RunPITRCloneRestore(ctx, "h", "leveltest", newName, "b1", src, clone, target); err != nil {
		t.Fatalf("RunPITRCloneRestore() error = %v", err)
	}

	query := func(container, user string) string {
		rc, err := rt.Exec(ctx, container, []string{"sh", "-c", `PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U ` + user + ` -d ` + user + ` -Atc "SELECT string_agg(val, ',') FROM probe"`})
		if err != nil {
			t.Fatalf("query %s: %v", container, err)
		}
		defer func() { _ = rc.Close() }()
		out, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("query %s: %v", container, err)
		}
		return strings.TrimSpace(string(out))
	}
	if got := query(clone, newName); got != "before" {
		t.Errorf("clone rows = %q, want %q", got, "before")
	}
	if got := query(src, "leveltest"); got != "before,after" {
		t.Errorf("source rows = %q, want both", got)
	}
}
