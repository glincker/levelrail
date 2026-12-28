package api

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type deadlineRuntime struct {
	*fakeExecAppRuntime
	execs, unbounded int
}

func (d *deadlineRuntime) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	d.execs++
	if _, ok := ctx.Deadline(); !ok {
		d.unbounded++
	}
	return (&scriptedRuntime{fakeExecAppRuntime: d.fakeExecAppRuntime}).ExecWithInput(ctx, id, cmd, stdin)
}

func TestExpireLogins_BoundsEachLogin(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	fake := &deadlineRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}}
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }),
		WithDatabaseAccess(db, dbaccess.DefaultTTLLimits()),
	)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "docs", Engine: store.EngineMongoDB, Version: "7"}); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(store.DatabaseAccessTimeLayout)
	if err := db.RecordDatabaseAccessUser(ctx, store.DatabaseAccessUser{
		ID: "u1", Database: "docs", Role: "reporter", Kind: store.DatabaseAccessKindUser, Preset: "read_only",
		CreatedAt: past, ExpiresAt: past, State: store.DatabaseAccessStateActive,
	}); err != nil {
		t.Fatal(err)
	}

	rt.ExpireLogins(ctx, time.Now())

	if fake.execs == 0 || fake.unbounded != 0 {
		t.Fatalf("execs = %d, without a deadline = %d", fake.execs, fake.unbounded)
	}
}
