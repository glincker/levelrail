package api

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type goneDatabaseDelete struct{ DatabaseStore }

func (goneDatabaseDelete) DeleteDesiredDatabase(context.Context, string) error {
	return store.ErrDatabaseNotFound
}

type failingDatabaseDelete struct{ DatabaseStore }

func (failingDatabaseDelete) DeleteDesiredDatabase(context.Context, string) error {
	return errors.New("delete refused")
}

func TestSecretRotationPolicyDroppedWithOrphanedPreviewService(t *testing.T) {
	rt, db, _, _ := newRotationRouter(t)
	ctx := context.Background()
	if err := db.UpsertSecretRotationPolicy(ctx, store.SecretRotationPolicy{ServiceName: "web", EnvKey: "JWT_SECRET", IntervalDays: 30}, time.Now()); err != nil {
		t.Fatal(err)
	}
	rt.dropRotationPolicies(ctx, "web")
	if ps, err := db.ListSecretRotationPolicies(ctx, "web"); err != nil || len(ps) != 0 {
		t.Fatalf("policies after drop = %d, %v", len(ps), err)
	}
}

func TestDatabaseBranchDiscardKeepsVolumeWhenRowStays(t *testing.T) {
	rt, db := newTestRouter(t)
	var resolved atomic.Int32
	rt.execRuntime = func(string) (docker.Runtime, error) { resolved.Add(1); return nil, errors.New("unused") }
	rt.databases = failingDatabaseDelete{DatabaseStore: db}
	rt.discardBranchDatabase(context.Background(), "branch-x", "")
	if resolved.Load() != 0 {
		t.Fatal("volume teardown ran although the database row was not deleted")
	}
}

func TestDatabaseBranchDiscardFreesVolumeWhenRowAlreadyGone(t *testing.T) {
	rt, db := newTestRouter(t)
	var resolved atomic.Int32
	rt.execRuntime = func(string) (docker.Runtime, error) { resolved.Add(1); return nil, errors.New("unused") }
	rt.databases = goneDatabaseDelete{DatabaseStore: db}
	rt.discardBranchDatabase(context.Background(), "branch-x", "")
	if resolved.Load() == 0 {
		t.Fatal("volume teardown skipped although the database row was already gone")
	}
}
