package api

import (
	"context"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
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

// gateRuntime holds the first command until gate closes.
type gateRuntime struct {
	*fakeExecAppRuntime
	execs   atomic.Int32
	started chan struct{}
	gate    chan struct{}
}

func (g *gateRuntime) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	if g.execs.Add(1) == 1 {
		close(g.started)
		<-g.gate
	}
	return (&scriptedRuntime{fakeExecAppRuntime: g.fakeExecAppRuntime}).ExecWithInput(ctx, id, cmd, stdin)
}

func TestExpireLogins_WaitsForAnEnableInProgress(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	fake := &gateRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}},
		started: make(chan struct{}), gate: make(chan struct{})}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	rt.dbAccess = db
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "docs", Engine: store.EngineMongoDB, Version: "7"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.RecordDatabaseAccessUser(ctx, store.DatabaseAccessUser{
		ID: "u1", Database: "docs", Role: "reporter", Kind: store.DatabaseAccessKindUser, Preset: "read_only",
		CreatedAt: now.UTC().Format(store.DatabaseAccessTimeLayout), ExpiresAt: now.Add(time.Hour).UTC().Format(store.DatabaseAccessTimeLayout),
	}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	enabled := make(chan struct{})
	wg.Go(func() {
		defer close(enabled)
		serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/docs/users/reporter/enable", ""))
	})
	select {
	case <-fake.started:
	case <-enabled:
		t.Fatal("the enable request never reached the database")
	}
	wg.Go(func() { rt.ExpireLogins(ctx, now.Add(2*time.Hour)) })
	time.Sleep(50 * time.Millisecond)
	during := fake.execs.Load()
	close(fake.gate)
	wg.Wait()
	if during != 1 {
		t.Fatalf("the sweep blocked the login while it was being switched on (%d commands)", during)
	}
	if fake.execs.Load() < 2 {
		t.Fatal("the sweep never blocked the login")
	}
}
