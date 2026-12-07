package application

import (
	"context"
	"slices"
	"strings"
	"testing"

	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func saveSidecars(t *testing.T, db *store.DB) {
	t.Helper()
	svc := store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000, Sidecars: []appspec.Sidecar{{Name: "logs", Image: "vector:1", Env: map[string]string{"X": "1"}}}}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatalf("save: %v", err)
	}
}

func TestSidecarsStartBeforeAppAndStopAfterIt(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	saveSidecars(t, db)
	got, err := db.GetDesiredService(ctx, "shop")
	if err != nil || len(got.Sidecars) != 1 || got.Sidecars[0].Image != "vector:1" {
		t.Fatalf("sidecars did not round trip: %+v %v", got, err)
	}
	if _, err := New("shop", db, rt).Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	var created []string
	for _, e := range rt.callOrder {
		if n, ok := strings.CutPrefix(e, "create:"); ok {
			created = append(created, n)
		}
	}
	if len(created) != 2 || !strings.Contains(created[0], sidecarSep+"logs") || strings.Contains(created[1], sidecarSep) {
		t.Fatalf("create order = %v, want the sidecar first and the app second", created)
	}
	if err := New("shop", db, rt).Teardown(ctx); err != nil {
		t.Fatalf("teardown: %v", err)
	}
	if names := containerNames(t, rt, "shop-"); len(names) != 0 {
		t.Fatalf("containers left after teardown: %v", names)
	}
	var removed []string
	for _, e := range rt.callOrder {
		if n, ok := strings.CutPrefix(e, "remove:"); ok {
			removed = append(removed, n)
		}
	}
	if len(removed) != 2 || strings.Contains(removed[0], sidecarSep) || !slices.ContainsFunc(removed, func(n string) bool { return strings.Contains(n, sidecarSep) }) {
		t.Fatalf("remove order = %v, want the app removed before its sidecar", removed)
	}
}
