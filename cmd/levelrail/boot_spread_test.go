package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// inertRuntime embeds a nil Runtime: controllers are only built here, never reconciled.
type inertRuntime struct{ docker.Runtime }

func spreadBootDeps(t *testing.T) dynamicSourceDeps {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return dynamicSourceDeps{db: db, runtime: inertRuntime{}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestSpreadBootSettingOffBuildsPlainController(t *testing.T) {
	deps := spreadBootDeps(t)
	svcs := []store.DesiredService{{Name: "web", Image: "img:1", Port: 80, Replicas: 3}}
	ctls := appControllersFor(context.Background(), deps, svcs)
	if _, ok := ctls[0].(*application.Controller); !ok {
		t.Fatalf("controller = %T, want the plain application controller with the setting off", ctls[0])
	}
}

func TestSpreadBootLeftoverSpreadGetsWrapper(t *testing.T) {
	deps := spreadBootDeps(t)
	svcs := []store.DesiredService{{Name: "web", Image: "img:1", Port: 80, Replicas: 2, ReplicaNodes: []string{"", ""}}}
	ctls := appControllersFor(context.Background(), deps, svcs)
	if _, ok := ctls[0].(*application.SpreadController); !ok {
		t.Fatalf("controller = %T, want the spread controller to unwind a leftover spread", ctls[0])
	}
	if ctls[0].Name() != application.ControllerName("web") {
		t.Fatalf("name = %q, want the plain application identity", ctls[0].Name())
	}
}

func TestSpreadBootActiveNodesResetEachPass(t *testing.T) {
	deps := spreadBootDeps(t)
	svc := store.DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}
	plan := func(context.Context, *store.DesiredService) ([]string, string) { return nil, "" }
	sd := spreadDepsFor(context.Background(), deps, svc, nil, nil, plan, newSpreadCleanup(context.Background(), deps, nil))
	if sd.Begin == nil {
		t.Fatal("spreadControllerFor must wire Begin so each pass resets the active nodes")
	}
	sd.Begin([]string{"", "n2"})
	if _, ok := sd.Build("", []int{}, nil).(noopSub); !ok {
		t.Fatal("a cleanup of the home node must be skipped while it serves a live replica")
	}
	sd.Begin([]string{"n2"})
	if _, ok := sd.Build("", []int{}, nil).(noopSub); ok {
		t.Error("the home node stayed active after the plan dropped it, its cleanup would never run")
	}
	sd.Begin(nil)
	if _, ok := sd.Build("", []int{}, nil).(noopSub); ok {
		t.Error("teardown reset must leave no node active")
	}
}

func TestSpreadBootSettledNodeLeavesCleanupSet(t *testing.T) {
	deps := spreadBootDeps(t)
	if err := deps.db.SaveDesiredService(context.Background(), store.DesiredService{Name: "svc-x", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	cl := newSpreadCleanup(context.Background(), deps, nil)
	if err := cl.track(context.Background(), "svc-x", "n1"); err != nil {
		t.Fatal(err)
	}
	if len(cl.list("svc-x")) != 1 {
		t.Fatal("row not stored")
	}
	if _, err := (noopSub{cleanup: cl, svc: "svc-x", node: "n1"}).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rows, _ := deps.db.ListSpreadCleanupNodes(context.Background(), "svc-x"); len(rows) != 0 {
		t.Errorf("cleanup set = %v, want empty once the node is known to be serving", rows)
	}
}

func TestSpreadCleanupSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "levelrail.db")
	open := func() dynamicSourceDeps {
		db, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return dynamicSourceDeps{db: db, runtime: inertRuntime{}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	}
	first := open()
	if err := first.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	sd := spreadDepsFor(ctx, first, store.DesiredService{Name: "web"}, nil, nil, nil, newSpreadCleanup(ctx, first, nil))
	if err := sd.Track("n7"); err != nil {
		t.Fatal(err)
	}
	if err := first.db.Close(); err != nil {
		t.Fatal(err)
	}
	second := open()
	again := spreadDepsFor(ctx, second, store.DesiredService{Name: "web"}, nil, nil, nil, newSpreadCleanup(ctx, second, nil))
	if got := again.Pending(); len(got) != 1 || got[0] != "n7" {
		t.Fatalf("pending after restart = %v, want [n7]", got)
	}
	again.Untrack("n7")
	if rows, _ := second.db.ListSpreadCleanupNodes(ctx, "web"); len(rows) != 0 {
		t.Errorf("rows after cleanup = %v, want none", rows)
	}
}

func TestSpreadTrackFailureIsReported(t *testing.T) {
	ctx := context.Background()
	deps := spreadBootDeps(t)
	sd := spreadDepsFor(ctx, deps, store.DesiredService{Name: "web"}, nil, nil, nil, newSpreadCleanup(ctx, deps, nil))
	if err := deps.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := sd.Track("n7"); err == nil {
		t.Fatal("Track must return the store error so the pass does not deploy to an unrecorded node")
	}
}

func TestSpreadReachableCleanupErrorKeepsRow(t *testing.T) {
	ctx := context.Background()
	deps := spreadBootDeps(t)
	if err := deps.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	cl := newSpreadCleanup(ctx, deps, nil)
	sub := cleanupSub{cleanup: cl, inner: failingSub{}, svc: "web", node: "n2"}
	if _, err := sub.Reconcile(ctx); err == nil {
		t.Fatal("want the cleanup error passed through")
	}
	rows, _ := deps.db.ListSpreadCleanupNodes(ctx, "web")
	if len(rows) != 1 || rows[0].NodeID != "n2" || rows[0].AttemptedAt.IsZero() {
		t.Fatalf("rows = %+v, want the n2 row with an attempt time so a docker error does not forget the node", rows)
	}
}

func spreadSettingsDeps(t *testing.T, settings map[string]string) dynamicSourceDeps {
	t.Helper()
	deps := spreadBootDeps(t)
	svc := runtimesettings.New(deps.db, func(string) (string, bool) { return "", false })
	for k, v := range settings {
		if _, err := svc.Set(context.Background(), k, json.RawMessage(v), "test"); err != nil {
			t.Fatal(err)
		}
	}
	deps.runtimeSettings = func() *runtimesettings.Service { return svc }
	return deps
}

func ageSpreadRow(t *testing.T, deps dynamicSourceDeps, col, node string, age time.Duration) {
	t.Helper()
	if _, err := deps.db.ExecContext(context.Background(), `UPDATE spread_cleanup_nodes SET `+col+` = ? WHERE node_id = ?`,
		time.Now().Add(-age).UTC().Format("2006-01-02T15:04:05.000000000Z"), node); err != nil {
		t.Fatal(err)
	}
}

func TestSpreadPendingHonorsAttemptTime(t *testing.T) {
	ctx := context.Background()
	deps := spreadSettingsDeps(t, map[string]string{api.KeyPlacementReplicaSpreadCleanupRetry: `"1h"`})
	if err := deps.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"recent", "stale"} {
		if err := deps.db.AddSpreadCleanupNode(ctx, "web", n); err != nil {
			t.Fatal(err)
		}
		ageSpreadRow(t, deps, "added_at", n, 5*time.Hour)
		if err := deps.db.RecordSpreadCleanupAttempt(ctx, "web", n); err != nil {
			t.Fatal(err)
		}
	}
	ageSpreadRow(t, deps, "attempted_at", "stale", 2*time.Hour)
	got := newSpreadCleanup(ctx, deps, nil).pending("web")
	if len(got) != 1 || got[0] != "stale" {
		t.Fatalf("pending = %v, want only the node whose last attempt is older than the retry wait", got)
	}
}

func TestSpreadExpirySkipsNodesInThePlan(t *testing.T) {
	ctx := context.Background()
	deps := spreadSettingsDeps(t, map[string]string{api.KeyPlacementReplicaSpreadCleanupMaxAge: `"2h"`})
	svc := store.DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2, ReplicaNodes: []string{"", "live"}}
	if err := deps.db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"live", "gone"} {
		if err := deps.db.AddSpreadCleanupNode(ctx, "web", n); err != nil {
			t.Fatal(err)
		}
		ageSpreadRow(t, deps, "added_at", n, 5*time.Hour)
	}
	cl := newSpreadCleanup(ctx, deps, []store.DesiredService{svc})
	if got := cl.list("web"); len(got) != 1 || got[0] != "live" {
		t.Fatalf("rows after expiry = %v, want the planned node kept and the departed one dropped", got)
	}
}

func TestSpreadTrackCommitsBeforeDeploy(t *testing.T) {
	deps := spreadBootDeps(t)
	svc := store.DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}
	if err := deps.db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	var seen []store.SpreadCleanupNode
	plan := func(context.Context, *store.DesiredService) ([]string, string) { return []string{"", "n2"}, "" }
	sd := spreadDepsFor(context.Background(), deps, svc, nil, nil, plan, newSpreadCleanup(context.Background(), deps, nil))
	sd.Build = func(node string, _ []int, _ application.DeployRecorder) application.SpreadSub {
		if node == "n2" {
			seen, _ = deps.db.ListSpreadCleanupNodes(context.Background(), "web")
		}
		return failingSub{}
	}
	_, _ = application.NewSpreadController("web", sd).Reconcile(context.Background())
	if len(seen) != 1 || seen[0].NodeID != "n2" {
		t.Fatalf("rows at deploy time = %v, want the n2 row already stored", seen)
	}
	rows, _ := deps.db.ListSpreadCleanupNodes(context.Background(), "web")
	if len(rows) != 1 {
		t.Errorf("rows after a failed deploy = %v, want the row kept", rows)
	}
}

type failingSub struct{}

func (failingSub) Reconcile(context.Context) (reconcile.Result, error) {
	res := reconcile.Result{Conditions: []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "DeployFailed"}}}
	return res, errors.New("deploy failed")
}
func (failingSub) Teardown(context.Context) error { return nil }

func offlineHomeDeps(t *testing.T) dynamicSourceDeps {
	deps := spreadBootDeps(t)
	deps.agentRegistry = agent.NewRegistry()
	return deps
}

func TestSpreadHomeNodeOfflineStillWrapped(t *testing.T) {
	deps := offlineHomeDeps(t)
	if err := deps.db.SaveNode(context.Background(), store.Node{ID: "home", Name: "home"}); err != nil {
		t.Fatal(err)
	}
	svcs := []store.DesiredService{{Name: "web", NodeID: "home", Image: "img:1", Port: 80, Replicas: 2, ReplicaNodes: []string{"home", ""}}}
	ctls := appControllersFor(context.Background(), deps, svcs)
	if _, ok := ctls[0].(*application.NodeOfflineController); ok {
		t.Fatalf("controller = %T, want the spread wrapper so replicas on reachable nodes keep running", ctls[0])
	}
	plan := func(context.Context, *store.DesiredService) ([]string, string) { return []string{"home", ""}, "" }
	sd := spreadDepsFor(context.Background(), deps, svcs[0], nil, nil, plan, newSpreadCleanup(context.Background(), deps, nil))
	if _, ok := sd.Build("home", []int{0}, nil).(offlineSub); !ok {
		t.Fatal("home sub is not the offline sub, so a deploy could reach the down node")
	}
}

func TestSpreadNonSpreadOfflineHomeStaysOffline(t *testing.T) {
	deps := offlineHomeDeps(t)
	svcs := []store.DesiredService{{Name: "web", NodeID: "home", Image: "img:1", Port: 80, Replicas: 1}}
	ctls := appControllersFor(context.Background(), deps, svcs)
	if _, ok := ctls[0].(*application.NodeOfflineController); !ok {
		t.Fatalf("controller = %T, want the node offline controller for a non-spread service", ctls[0])
	}
}

func TestSpreadBootCanaryCloneStaysPlain(t *testing.T) {
	deps := spreadBootDeps(t)
	svcs := []store.DesiredService{{Name: store.CanaryServiceName("web"), Image: "img:2", Port: 80, Replicas: 3}}
	if spreadWanted(context.Background(), deps, svcs[0], newSpreadCleanup(context.Background(), deps, svcs)) {
		t.Fatal("spreadWanted = true for a canary clone, want false")
	}
}

// Saving the same image again (a deploy retry) or restarting must give the app a
// new revision, so the engine drops the failure backoff.
func TestServiceRevisionChangesOnRetryAndRestart(t *testing.T) {
	deps := spreadBootDeps(t)
	ctx := context.Background()
	rev := func() string {
		t.Helper()
		svcs, err := deps.db.ListDesiredServices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		r, ok := withServiceRevisions(appControllersFor(ctx, deps, svcs), svcs)[0].(interface{ Revision() string })
		if !ok {
			t.Fatal("app controller carries no revision")
		}
		return r.Revision()
	}
	svc := store.DesiredService{Name: "web", Image: "img:1", Port: 80}
	if err := deps.db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	first := rev()
	if again := rev(); again != first {
		t.Fatalf("revision moved without a write: %q to %q", first, again)
	}
	if err := deps.db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	retried := rev()
	if retried == first {
		t.Fatal("a same image deploy kept the revision")
	}
	if err := deps.db.RestartService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if rev() == retried {
		t.Fatal("a restart kept the revision")
	}
}

// An edit, a stop or a move must give a database a new revision; what a pass records must not,
// or the breaker would never open.
func TestDatabaseRevisionFollowsDesiredStateOnly(t *testing.T) {
	deps := offlineHomeDeps(t)
	ctx := context.Background()
	d := store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	rev := func() string {
		t.Helper()
		dbs, err := deps.db.ListDesiredDatabases(ctx)
		if err != nil {
			t.Fatal(err)
		}
		r, ok := withDatabaseRevisions(databaseControllersFor(ctx, deps, dbs), dbs)[0].(interface{ Revision() string })
		if !ok {
			t.Fatal("database controller carries no revision")
		}
		return r.Revision()
	}
	if err := deps.db.SaveDesiredDatabase(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name  string
		write func() error
		moves bool
	}{
		{"nothing", func() error { return nil }, false},
		{"volume resolved by a pass", func() error { return deps.db.SetDatabaseVolumeResolved(ctx, "main") }, false},
		{"same settings saved again", func() error { return deps.db.SaveDesiredDatabase(ctx, d) }, true},
		{"stop", func() error { return deps.db.UpdateDatabaseSuspended(ctx, "main", true) }, true},
		{"move", func() error { return deps.db.UpdateDatabaseNode(ctx, "main", "n2") }, true},
	} {
		before := rev()
		time.Sleep(2 * time.Millisecond) // updated_at has millisecond resolution
		if err := step.write(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if moved := rev() != before; moved != step.moves {
			t.Errorf("%s: revision moved = %t, want %t", step.name, moved, step.moves)
		}
	}
}

type namedController struct {
	failingSub
	name string
}

func (n namedController) Name() string { return n.name }

// The endpoint a crash looping engine keeps rewriting and gateway activity must not close the breaker.
func TestModelRevisionFollowsDesiredStateOnly(t *testing.T) {
	db := spreadBootDeps(t).db
	ctx := context.Background()
	rev := func() string {
		t.Helper()
		list, err := db.ListModels(ctx)
		if err != nil {
			t.Fatal(err)
		}
		r, ok := withModelRevisions([]reconcile.Controller{namedController{name: models.ControllerName("m")}}, list)[0].(interface{ Revision() string })
		if !ok {
			t.Fatal("model controller carries no revision")
		}
		return r.Revision()
	}
	if err := db.SaveModel(ctx, store.Model{Name: "m", Engine: "ollama", ModelRef: "llama3"}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name  string
		write func() error
		moves bool
	}{
		{"endpoint seen by a pass", func() error { return db.SetModelEndpoint(ctx, "m", "127.0.0.1:4000") }, false},
		{"gateway request", func() error { return db.TouchModel(ctx, "m", time.Now()) }, false},
		{"restart", func() error { return db.RestartModel(ctx, "m") }, true},
		{"residency edit", func() error { return db.SetModelResidency(ctx, "m", store.ResidencyOnDemand, 60, time.Now()) }, true},
		{"delete", func() error { return db.MarkModelDeleting(ctx, "m") }, true},
	} {
		before := rev()
		if err := step.write(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if moved := rev() != before; moved != step.moves {
			t.Errorf("%s: revision moved = %t, want %t", step.name, moved, step.moves)
		}
	}
}
