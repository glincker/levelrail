package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type fakeMongoPITRRunner struct {
	validateErr error
	calls       chan backup.MongoPITRRestore
}

func (f *fakeMongoPITRRunner) Validate(context.Context, backup.MongoPITRRestore) error {
	return f.validateErr
}

func (f *fakeMongoPITRRunner) Run(_ context.Context, req backup.MongoPITRRestore) error {
	f.calls <- req
	return nil
}

var (
	_ MongoPITRRestoreRunner = (*fakeMongoPITRRunner)(nil)
	_ MongoPITRRestoreRunner = (*backup.MongoPITRRunner)(nil)
)

func TestHandleTriggerMongoPITRRestore(t *testing.T) {
	ctx := context.Background()
	const path = "/api/v1/databases/main/pitr-restore"
	const valid = `{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z","restore_as":"mongo-copy"}`
	setup := func(t *testing.T, opts ...Option) (*Router, *store.DB, *http.Cookie) {
		t.Helper()
		db := openTestDB(t)
		rt := NewRouter(discardLogger(), testBrand(), db, opts...)
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineMongoDB, Version: "7"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDatabaseEnvironment(ctx, "main", "env_production"); err != nil {
			t.Fatal(err)
		}
		return rt, db, loginTestSession(t, rt, db)
	}

	t.Run("no runner", func(t *testing.T) {
		rt, _, cookie := setup(t)
		composeDo(t, rt, cookie, http.MethodPost, path, valid, http.StatusNotImplemented)
	})

	t.Run("refused requests create nothing", func(t *testing.T) {
		runner := &fakeMongoPITRRunner{calls: make(chan backup.MongoPITRRestore, 1)}
		rt, db, cookie := setup(t, WithMongoPITRRestoreRunner(runner))
		for _, body := range []string{
			`{"target_time":"2026-08-14T03:00:00Z","restore_as":"mongo-copy"}`,
			`{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z","restore_as":"Bad_Name"}`,
			`{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z","restore_as":"main"}`,
			`{"base_backup_id":"bbh_1","target_time":"yesterday","restore_as":"mongo-copy"}`,
		} {
			composeDo(t, rt, cookie, http.MethodPost, path, body, http.StatusBadRequest)
		}
		runner.validateErr = &backup.MongoPITRRefusal{}
		composeDo(t, rt, cookie, http.MethodPost, path, valid, http.StatusConflict)
		if _, err := db.GetDesiredDatabase(ctx, "mongo-copy"); err == nil {
			t.Fatal("a refused restore created the new database")
		}
	})

	t.Run("accepted", func(t *testing.T) {
		runner := &fakeMongoPITRRunner{calls: make(chan backup.MongoPITRRestore, 2)}
		rt, db, cookie := setup(t, WithMongoPITRRestoreRunner(runner))
		composeDo(t, rt, cookie, http.MethodPost, path, valid, http.StatusAccepted)
		select {
		case got := <-runner.calls:
			if got.Source.Name != "main" || got.NewName != "mongo-copy" || got.BackupID != "bbh_1" ||
				!got.Target.Equal(time.Date(2026, 8, 14, 3, 0, 0, 0, time.UTC)) {
				t.Errorf("run = %+v", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Run was not called")
		}
		if len(runner.calls) != 0 {
			t.Error("Run was called more than once")
		}
		copied, err := db.GetDesiredDatabase(ctx, "mongo-copy")
		if err != nil || !copied.Suspended {
			t.Fatalf("copy = %+v, err = %v, want it suspended", copied, err)
		}
		env, err := db.EnvironmentOfDatabase(ctx, "mongo-copy")
		if err != nil || env == nil || env.ID != "env_production" {
			t.Fatalf("copy environment = %+v, err = %v, want env_production", env, err)
		}
	})
}
