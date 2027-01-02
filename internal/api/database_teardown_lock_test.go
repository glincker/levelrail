package api

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseTeardownWaitsForNameLockAndSkipsRecreated(t *testing.T) {
	t.Parallel()
	for _, retry := range []bool{false, true} {
		name := "td-lock-scheduled"
		if retry {
			name = "td-lock-retry"
		}
		db := openTestDB(t)
		rt := NewRouter(discardLogger(), testBrand(), db)
		fake := &flakyTeardownRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}}
		rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
		ctx := context.Background()
		unlock := lockAppName(name)
		done := make(chan error, 1)
		if retry {
			if err := rt.recordDatabaseTeardown(ctx, name, "", true); err != nil {
				t.Fatal(err)
			}
			go func() { done <- rt.RetryDatabaseTeardowns(ctx) }()
		} else {
			rt.scheduleDatabaseTeardown(name, "", true)
			done <- nil
		}
		time.Sleep(100 * time.Millisecond)
		if jobs, _ := db.ListDatabaseTeardownJobs(ctx); len(jobs) != 1 {
			t.Fatalf("retry=%v: teardown ran while the name was locked: %+v", retry, jobs)
		}
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		unlock()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			jobs, err := db.ListDatabaseTeardownJobs(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(jobs) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("retry=%v: superseded job not cleared: %+v", retry, jobs)
			}
			time.Sleep(10 * time.Millisecond)
		}
		lockAppName(name)()
		if fake.removeCalls != 0 {
			t.Fatalf("retry=%v: recreated database torn down", retry)
		}
	}
}

// replacingDumper resets the database while the masked dump is being taken.
type replacingDumper struct {
	maskDumpFake
	replace func()
}

func (d replacingDumper) Dump(context.Context, string, string, bool) (io.ReadCloser, string, error) {
	d.replace()
	return io.NopCloser(strings.NewReader("dump")), "snapshot", nil
}

func seedMaskedBranch(t *testing.T, db *store.DB, state string) store.DatabaseBranch {
	t.Helper()
	ctx := context.Background()
	for _, name := range []string{"app", "app-copy"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	row := store.DatabaseBranch{ID: "b1", DatabaseName: "app-copy", ParentName: "app", RootName: "app", Mode: dbbranch.ModeAnonymized, Source: "live", ClonePath: "dump", State: state, CreatedAt: "t", UpdatedAt: "t"}
	if err := db.CreateDatabaseBranch(ctx, row); err != nil {
		t.Fatal(err)
	}
	return row
}

func replaceBranchDatabase(t *testing.T, db *store.DB, row store.DatabaseBranch) {
	t.Helper()
	ctx := context.Background()
	if err := db.DeleteDesiredDatabase(ctx, row.DatabaseName); err != nil {
		t.Error(err)
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: row.DatabaseName, Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Error(err)
	}
	row.State = dbbranch.StateResetting
	if err := db.CreateDatabaseBranch(ctx, row); err != nil {
		t.Error(err)
	}
}

func TestMaskedRebuildLeavesResetCopyAlone(t *testing.T) {
	rt, db, _ := newBranchRouter(t, nil)
	row := seedMaskedBranch(t, db, dbbranch.StateMasking)
	rt.databaseMasker = &maskExecFake{}
	rt.execRuntime = func(string) (docker.Runtime, error) { return maskRuntimeFake{}, nil }
	rt.branchCloner = &routerBranchCloner{rt: rt, restorer: maskDumpFake{}, dumper: replacingDumper{replace: func() { replaceBranchDatabase(t, db, row) }}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.rebuildMaskedCopy(ctx, row, store.EnginePostgres); err == nil {
		t.Fatal("rebuild of a replaced copy must be refused")
	}
	got, err := db.GetDesiredDatabase(ctx, row.DatabaseName)
	if err != nil || got.Suspended {
		t.Fatalf("new copy was touched: %+v %v", got, err)
	}
}

func TestBranchSweepLeavesResetCopyAlone(t *testing.T) {
	rt, db, _ := newBranchRouter(t, nil)
	row := seedMaskedBranch(t, db, dbbranch.StateFailed)
	ctx := context.Background()
	unlock := lockAppName(row.DatabaseName)
	done := make(chan struct{})
	go func() {
		rt.SweepInFlightBranches(ctx)
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	replaceBranchDatabase(t, db, row)
	unlock()
	<-done
	got, err := db.GetDesiredDatabase(ctx, row.DatabaseName)
	if err != nil || got.Suspended {
		t.Fatalf("new copy was touched: %+v %v", got, err)
	}
}

// replacingStore resets the database once the clone is marked failed, or once its missing branch row was read.
type replacingStore struct {
	*store.DB
	onFailed, onNoBranch func()
}

func (s replacingStore) UpdateDatabaseBranchState(ctx context.Context, id, from, to, reason, at string) error {
	err := s.DB.UpdateDatabaseBranchState(ctx, id, from, to, reason, at)
	if err == nil && to == dbbranch.StateFailed && s.onFailed != nil {
		s.onFailed()
	}
	return err
}

func (s replacingStore) GetDatabaseBranch(ctx context.Context, name string) (store.DatabaseBranch, error) {
	b, err := s.DB.GetDatabaseBranch(ctx, name)
	if errors.Is(err, store.ErrDatabaseBranchNotFound) && s.onNoBranch != nil {
		s.onNoBranch()
	}
	return b, err
}

func TestFailedCloneCleansUpOnlyItsOwnDatabase(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		rt, db, _ := newBranchRouter(t, nil)
		row := seedMaskedBranch(t, db, dbbranch.StateRequested)
		rt.execRuntime = func(string) (docker.Runtime, error) { return maskRuntimeFake{}, nil }
		st := replacingStore{DB: db}
		if replaced {
			st.onFailed = func() { replaceBranchDatabase(t, db, row) }
		}
		rt.databases = st
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		// No masker is configured, so the copy always fails.
		if err := (&routerBranchCloner{rt: rt, dumper: maskDumpFake{}, restorer: maskDumpFake{}}).Run(ctx, row, store.EnginePostgres); err == nil {
			t.Fatal("clone must fail")
		}
		got, err := db.GetDesiredDatabase(context.Background(), row.DatabaseName)
		if err != nil || got.Suspended == replaced {
			t.Fatalf("replaced=%v: suspended=%v err=%v", replaced, got.Suspended, err)
		}
	}
}

func TestUnmaskedPreviewCopyCleanupLeavesRecreatedDatabaseAlone(t *testing.T) {
	ctx := context.Background()
	for _, replaced := range []bool{false, true} {
		rt, db, _ := newBranchRouter(t, nil)
		rt.execRuntime = func(string) (docker.Runtime, error) { return maskRuntimeFake{}, nil }
		save := func() {
			if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pr-db", Engine: store.EnginePostgres, Version: "16"}); err != nil {
				t.Error(err)
			}
		}
		save()
		st := replacingStore{DB: db}
		if replaced {
			st.onNoBranch = sync.OnceFunc(func() {
				if err := db.DeleteDesiredDatabase(ctx, "pr-db"); err != nil {
					t.Error(err)
				}
				save()
			})
		}
		rt.databases = st
		if _, err := rt.applyMaskedPreviewSeed(ctx, "p1", "pr-1", "app", store.PreviewEphemeralDatabase{DatabaseName: "pr-db", Engine: store.EnginePostgres}, maskingPlan{}, false, false); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetDesiredDatabase(ctx, "pr-db")
		if err != nil || got.Suspended == replaced {
			t.Fatalf("replaced=%v: suspended=%v err=%v", replaced, got.Suspended, err)
		}
	}
}

func TestFailedBranchPurgeSurvivesRetry(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		state   string
		retried bool
	}{{dbbranch.StateFailed, true}, {dbbranch.StateReady, false}} {
		rt, db, _ := newBranchRouter(t, nil)
		fake := &flakyTeardownRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}, removeErr: errors.New("docker unavailable")}
		rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
		ctx := context.Background()
		row := seedMaskedBranch(t, db, tc.state)
		d, err := db.GetDesiredDatabase(ctx, row.DatabaseName)
		if err != nil {
			t.Fatal(err)
		}
		if err := rt.cleanupBranchInstance(ctx, row.DatabaseName, d.InstanceID); err == nil {
			t.Fatal("cleanup must report the runtime failure")
		}
		fake.removeErr = nil
		calls := fake.removeCalls
		if err := rt.RetryDatabaseTeardowns(ctx); err != nil {
			t.Fatal(err)
		}
		if got := fake.removeCalls > calls; got != tc.retried {
			t.Errorf("%s: retried = %v, want %v", tc.state, got, tc.retried)
		}
		jobs, err := db.ListDatabaseTeardownJobs(ctx)
		if err != nil || len(jobs) != 0 {
			t.Errorf("%s: jobs = %v, %v, want none", tc.state, jobs, err)
		}
	}
}
