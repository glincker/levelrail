package api

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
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
