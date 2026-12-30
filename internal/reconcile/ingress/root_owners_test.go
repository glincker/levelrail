package ingress

import (
	"context"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestReconcilePublishesRootOwnerOnlyForARunningApp(t *testing.T) {
	web := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.roots.test"}}
	down := store.DesiredService{Name: "down", Image: "img:v1", Port: 80, Domains: []string{"down.roots.test"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(web.Name, web.Image, ""), 34567)
	c := New(&fakeStore{services: []store.DesiredService{web, down}}, rt, &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)))
	t.Cleanup(func() { ingress.PublishRootOwners(nil, nil, nil) })

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if app, _ := ingress.RootOwner("web.roots.test"); app != "web" {
		t.Errorf("RootOwner(web) = %q, want web", app)
	}
	if app, known := ingress.RootOwner("down.roots.test"); known {
		t.Errorf("RootOwner(down) = %q, want unknown", app)
	}
}
