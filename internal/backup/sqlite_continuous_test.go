package backup

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestVolumeLockShortCopy(t *testing.T) {
	l := &volumeLockSet{}
	release, ok := l.acquire("web", "data", true)
	if !ok {
		t.Fatal("acquire short")
	}
	if l.running("web", "data") {
		t.Fatal("a short copy must not read as a running backup")
	}
	if _, ok := l.acquire("web", "data", true); ok {
		t.Fatal("two short copies overlapped")
	}
	got := make(chan bool, 1)
	go func() {
		r, ok := l.lock(context.Background(), "web", "data")
		if ok {
			r()
		}
		got <- ok
	}()
	select {
	case <-got:
		t.Fatal("full backup did not wait for the short copy")
	case <-time.After(2 * shortCopyPoll):
	}
	release()
	if !<-got {
		t.Fatal("full backup failed after the short copy ended")
	}
	full, _ := l.tryLock("web", "data")
	defer full()
	if _, ok := l.lock(context.Background(), "web", "data"); ok {
		t.Fatal("a second full backup must fail at once")
	}
}

type fakeContinuousStore struct {
	list    []store.ServiceVolumeBackupConfig
	copied  int
	errMsg  string
	deleted []string
	missing map[string]bool
	dropped []string
}

func (f *fakeContinuousStore) DeleteServiceVolumeBackups(_ context.Context, name string) error {
	f.dropped = append(f.dropped, name)
	return nil
}

func (f *fakeContinuousStore) ListContinuousServiceVolumes(context.Context) ([]store.ServiceVolumeBackupConfig, error) {
	return f.list, nil
}

func (f *fakeContinuousStore) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	if f.missing[name] {
		return nil, store.ErrServiceNotFound
	}
	return &store.DesiredService{}, nil
}

func (f *fakeContinuousStore) ResolveServiceVolumeDockerName(context.Context, string, string) (string, error) {
	return "vol", nil
}

func (f *fakeContinuousStore) RecordContinuousCopy(context.Context, string, string, string, int64) error {
	f.copied++
	f.errMsg = ""
	return nil
}

func (f *fakeContinuousStore) RecordContinuousError(_ context.Context, _, _, msg string) error {
	f.errMsg = msg
	return nil
}

func (f *fakeContinuousStore) PruneContinuousVolumeBackups(context.Context, string, string, int) ([]store.PrunedBackup, error) {
	return nil, nil
}

func (f *fakeContinuousStore) DeleteBackupHistory(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func TestSqliteContinuousTick(t *testing.T) {
	history := &fakeHistoryStore{targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()}}
	up := &fakeUploader{err: errors.New("boom")}
	now := time.Date(2026, 8, 14, 3, 0, 0, 0, time.UTC)
	fake := &sqliteCopyFake{stat: "db 100 7 t1\nmode 2\n"}
	st := &fakeContinuousStore{list: []store.ServiceVolumeBackupConfig{{ServiceName: "web", VolumeName: "data", BackupTargetID: "bkt_test", SqlitePath: "app.db"}}}
	limit := int64(1000)
	loop := &SqliteContinuous{
		Store:  st,
		Runner: &Runner{Store: history, Secrets: newTestSecrets(), Uploader: up, WorkDir: t.TempDir(), Now: func() time.Time { return now }},
		Local:  fake.runtime(),
		Settings: func(context.Context) runtimesettings.BackupContinuous {
			return runtimesettings.BackupContinuous{Interval: time.Minute, MaxBytes: limit, Keep: 2, Timeout: time.Minute, Concurrency: 1}
		},
	}
	tick := func() {
		loop.Tick(context.Background())
		now = now.Add(2 * time.Minute)
	}

	tick()
	if st.copied != 0 || !strings.Contains(st.errMsg, "boom") || len(st.deleted) != 1 {
		t.Fatalf("failed upload: copied=%d err=%q deleted=%v", st.copied, st.errMsg, st.deleted)
	}
	up.err = nil
	tick()
	if st.copied != 1 || st.errMsg != "" || up.gotBody != "copy-bytes" || !strings.Contains(up.gotKey, store.ContinuousCopyMarker) || !strings.HasSuffix(up.gotKey, ".db") {
		t.Fatalf("retry: copied=%d err=%q key=%q", st.copied, st.errMsg, up.gotKey)
	}
	tick()
	if st.copied != 1 || len(history.started) != 2 {
		t.Fatalf("unchanged database was copied again: %d rows", len(history.started))
	}
	limit, fake.stat = 10, "db 100 7 t2\nmode 2\n"
	tick()
	if st.errMsg == "" || len(history.started) != 2 {
		t.Fatalf("oversized: err=%q rows=%d", st.errMsg, len(history.started))
	}
}

type listingRuntime struct {
	docker.Runtime
	list    []docker.ContainerState
	removed []string
}

func (r *listingRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return r.list, nil
}

func (r *listingRuntime) Remove(_ context.Context, id string, _ bool) error {
	r.removed = append(r.removed, id)
	return nil
}

func TestSqliteContinuousSweepNeedsLabelAndPrefix(t *testing.T) {
	label := map[string]string{sqliteCopyLabel: "true"}
	rt := &listingRuntime{list: []docker.ContainerState{
		{ID: "orphan", Name: sqliteCopyPrefix + "-aa", Labels: label},
		{ID: "unlabelled", Name: sqliteCopyPrefix + "-bb"},
		{ID: "userapp", Name: "sqlitecopy-web", Labels: label},
	}}
	(&SqliteContinuous{}).sweep(context.Background(), "local", rt)
	if len(rt.removed) != 1 || rt.removed[0] != "orphan" {
		t.Fatalf("removed = %v", rt.removed)
	}
}

func TestSqliteCopierReplacesHelperOnTheOldNode(t *testing.T) {
	fake := &sqliteCopyFake{stat: "db 1 7 t\nmode 1\n"}
	old, next := fake.runtime(), fake.runtime()
	c := &SqliteContinuousCopier{Runtime: old, Node: "a"}
	for _, step := range []struct {
		rt   docker.Runtime
		node string
	}{{old, "a"}, {next, "b"}} {
		c.Runtime, c.Node = step.rt, step.node
		res, err := c.Copy(context.Background(), "vol", "a.db", testCopyLimits, &strings.Builder{})
		if err != nil || res.Skipped {
			t.Fatalf("node %s: %+v %v", step.node, res, err)
		}
	}
	if old.removed != 1 || next.removed != 0 || len(next.specs) != 1 {
		t.Fatalf("old removed=%d new removed=%d creates=%d", old.removed, next.removed, len(next.specs))
	}
}

func TestSqliteContinuousDropsSchedulesOfDeletedApps(t *testing.T) {
	now := time.Date(2026, 8, 14, 3, 0, 0, 0, time.UTC)
	st := &fakeContinuousStore{
		list:    []store.ServiceVolumeBackupConfig{{ServiceName: "gone", VolumeName: "data", BackupTargetID: "bkt_test", SqlitePath: "app.db"}},
		missing: map[string]bool{"gone": true},
	}
	fake := &sqliteCopyFake{stat: "db 100 7 t1\nmode 2\n"}
	loop := &SqliteContinuous{
		Store:  st,
		Runner: &Runner{Store: &fakeHistoryStore{}, Secrets: newTestSecrets(), WorkDir: t.TempDir(), Now: func() time.Time { return now }},
		Local:  fake.runtime(),
		Settings: func(context.Context) runtimesettings.BackupContinuous {
			return runtimesettings.BackupContinuous{Interval: time.Minute, MaxBytes: 1000, Keep: 2, Timeout: time.Minute, Concurrency: 1}
		},
	}
	loop.Tick(context.Background())
	if len(st.dropped) != 1 || st.dropped[0] != "gone" || st.errMsg != "" || st.copied != 0 {
		t.Fatalf("dropped=%v err=%q copied=%d", st.dropped, st.errMsg, st.copied)
	}
}
