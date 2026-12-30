package api

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestPruneStaleComposeServicesClearsSecrets(t *testing.T) {
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	mgr := secrets.NewManager(db, mk)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSecretSetter(mgr))
	seedApp(t, db, "web")
	seedApp(t, db, "worker")
	ctx := context.Background()
	if err := mgr.SetValue(ctx, "worker", "TOKEN", "s3cret"); err != nil {
		t.Fatal(err)
	}
	prev := []store.DesiredService{{Name: "web"}, {Name: "worker"}}
	rt.pruneStaleComposeServices(ctx, "web", prev, prev[:1])
	if _, err := mgr.Resolve(ctx, "worker", "TOKEN"); !errors.Is(err, secrets.ErrValueNotFound) {
		t.Fatalf("pruned service secret still resolvable: %v", err)
	}
}

func TestComposePruneDropsRotationPolicy(t *testing.T) {
	rt, db, _, _ := newRotationRouter(t)
	ctx := context.Background()
	seedApp(t, db, "worker")
	if err := db.UpsertSecretRotationPolicy(ctx, store.SecretRotationPolicy{ServiceName: "worker", EnvKey: "TOKEN", IntervalDays: 30}, time.Now()); err != nil {
		t.Fatal(err)
	}
	prev := []store.DesiredService{{Name: "web"}, {Name: "worker"}}
	rt.pruneStaleComposeServices(ctx, "web", prev, prev[:1])
	if ps, err := db.ListSecretRotationPolicies(ctx, "worker"); err != nil || len(ps) != 0 {
		t.Fatalf("policies after prune = %d, %v", len(ps), err)
	}
}

func TestComposePruneDropsImageHoldersOfThatServiceOnly(t *testing.T) {
	rt, db, _, daemon, _ := newGuardRouter(t)
	ctx := context.Background()
	seedApp(t, db, "worker")
	daemon.refs["t-rollback/worker:dep_w"] = "sha256:w"
	if err := db.SaveRollbackPin(ctx, store.RollbackPin{ServiceName: "worker", DeployAttemptID: "dep_w", Image: "worker:1", ImageID: "sha256:w", PinRef: "t-rollback/worker:dep_w", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rt.imageGuard.SyncHolders(ctx); err != nil || len(daemon.holders) != 2 {
		t.Fatalf("sync = %v, holders %v", err, daemon.holders)
	}
	prev := []store.DesiredService{{Name: "web"}, {Name: "worker"}}
	rt.pruneStaleComposeServices(ctx, "web", prev, prev[:1])
	// The pin row goes after the holders, so its absence means the cleanup is done.
	deadline := time.Now().Add(10 * time.Second)
	for {
		pins, err := db.ListRollbackPins(ctx, "worker")
		if err != nil {
			t.Fatal(err)
		}
		if len(pins) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rollback pin of the pruned service was not removed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(daemon.holders) != 1 {
		t.Fatalf("holders = %v, want only the one of web", daemon.holders)
	}
	for _, h := range daemon.holders {
		if h.App != "web" {
			t.Fatalf("holder left for %q", h.App)
		}
	}
}

func TestComposePruneRemovesFunctionRoutes(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	prev := []store.DesiredService{
		{Name: "web", Image: "nginx:1", Port: 80, Domains: []string{"example.com"}},
		{Name: "fn", Image: "nginx:1", Port: 80, Domains: []string{"fn.example.com"}},
	}
	for _, s := range prev {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	// One rule on a surviving app's domain, one on the pruned service's own.
	spec := []byte(`{"rules":[{"name":"function:fn","match":{"kind":"prefix","path":"/hi"},"action":"app","app":"fn"}]}`)
	for _, s := range prev {
		if err := db.SetDomainTrafficPolicy(ctx, s.Domains[0], trafficpolicy.KindForwarders, spec); err != nil {
			t.Fatal(err)
		}
	}
	rt.pruneStaleComposeServices(ctx, "web", prev, prev[:1])
	for _, s := range prev {
		if _, found, err := db.GetDomainTrafficPolicy(ctx, s.Domains[0], trafficpolicy.KindForwarders); err != nil || found {
			t.Errorf("route on %s after prune = %v %v", s.Domains[0], found, err)
		}
	}
}
