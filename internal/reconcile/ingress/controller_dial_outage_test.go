package ingress

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestDialForService_KeepsLastBackendWhenDockerErrors(t *testing.T) {
	svc := store.DesiredService{Name: "web", Image: "web:1", Port: 80}
	name := application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)
	rt := newFakeRuntime()
	rt.seedRunning(name, 4321)
	c := New(&fakeStore{}, rt, &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)))

	dial, ok := c.dialForService(context.Background(), svc, true)
	if !ok || dial != "127.0.0.1:4321" {
		t.Fatalf("healthy dial = %q, %t", dial, ok)
	}

	rt.seedInspectErr(name, errors.New("cannot connect to the Docker daemon"))
	dial, ok = c.dialForService(context.Background(), svc, true)
	if !ok || dial != "127.0.0.1:4321" {
		t.Fatalf("dial during outage = %q, %t, want the last known backend", dial, ok)
	}

	other := store.DesiredService{Name: "never-seen", Image: "x:1", Port: 80}
	otherName := application.ContainerName(other.Name, application.NameImage(other), other.RestartNonce)
	rt.seedInspectErr(otherName, errors.New("cannot connect to the Docker daemon"))
	if _, ok := c.dialForService(context.Background(), other, true); ok {
		t.Fatal("a service never resolved must not get an invented backend")
	}
}

// engineDown fails every inspect and listing while down is set, like an unreachable daemon.
type engineDown struct {
	*fakeRuntime
	down, listDown bool
}

func (e *engineDown) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	if e.down {
		return nil, errors.New("cannot connect to the Docker daemon")
	}
	return e.fakeRuntime.InspectByName(ctx, name)
}

func (e *engineDown) ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	if e.down || e.listDown {
		return nil, errors.New("cannot connect to the Docker daemon")
	}
	return e.fakeRuntime.ListByPrefix(ctx, prefix)
}

// A Controller is rebuilt every pass, so the saved backend must live in the shared option.
func TestDialForService_LastBackendSurvivesNextPass(t *testing.T) {
	ctx := context.Background()
	age := time.Hour
	shared := NewRemoteDials(func() time.Duration { return age })
	svc := store.DesiredService{Name: "web", Image: "web:1", Port: 80}
	rt := &engineDown{fakeRuntime: newFakeRuntime()}
	rt.seedRunning(containerTarget(svc), 4321)
	pass := func() *Controller {
		return New(&fakeStore{}, rt, &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)), WithRemoteDials(shared))
	}
	if dial, ok := pass().dialForService(ctx, svc, true); !ok || dial != "127.0.0.1:4321" {
		t.Fatalf("healthy dial = %q, %t", dial, ok)
	}

	rt.down = true
	if dial, ok := pass().dialForService(ctx, svc, true); !ok || dial != "127.0.0.1:4321" {
		t.Fatalf("next pass during outage = %q, %t, want the last known backend", dial, ok)
	}
	for name, changed := range map[string]store.DesiredService{
		"redeployed": {Name: "web", Image: "web:2", Port: 80},
		"port":       {Name: "web", Image: "web:1", Port: 9000},
		"restarted":  {Name: "web", Image: "web:1", Port: 80, RestartNonce: "2"},
		"moved":      {Name: "web", Image: "web:1", Port: 80, NodeID: "n2"},
	} {
		if dial, ok := pass().dialForService(ctx, changed, true); ok {
			t.Errorf("%s app reused its old backend %q", name, dial)
		}
	}
	age = -time.Second
	if _, ok := pass().dialForService(ctx, svc, true); ok {
		t.Fatal("a backend past its age limit was reused")
	}
	age = time.Hour

	for name, services := range map[string][]store.DesiredService{
		"deleted":   nil,
		"suspended": {{Name: "web", Image: "web:1", Port: 80, Suspended: true}},
		"moved":     {{Name: "web", Image: "web:1", Port: 80, NodeID: "n2"}},
	} {
		pass().rememberLocalDial(svc, "127.0.0.1:4321")
		shared.keep(services)
		if _, ok := pass().dialForService(ctx, svc, true); ok {
			t.Errorf("%s app kept its backend", name)
		}
	}

	// The engine answered that nothing runs, so the freed port may now be another app's.
	pass().rememberLocalDial(svc, "127.0.0.1:4321")
	rt.down = false
	rt.seedStopped(containerTarget(svc))
	if _, ok := pass().dialForService(ctx, svc, true); ok {
		t.Fatal("a stopped app was routed")
	}
	rt.down = true
	if dial, ok := pass().dialForService(ctx, svc, true); ok {
		t.Fatalf("a stopped app's freed port %q was reused during an outage", dial)
	}

	// Inspect answered stopped, then the listing failed: the answer wins over the saved port.
	rt.down = false
	rt.seedRunning(containerTarget(svc), 4321)
	if _, ok := pass().dialForService(ctx, svc, true); !ok {
		t.Fatal("a running app was not routed")
	}
	rt.seedStopped(containerTarget(svc))
	rt.listDown = true
	if dial, ok := pass().dialForService(ctx, svc, true); ok {
		t.Fatalf("a stopped app's port %q was reused when only the listing failed", dial)
	}
	rt.down = true
	if dial, ok := pass().dialForService(ctx, svc, true); ok {
		t.Fatalf("a stopped app's port %q was still saved", dial)
	}
}
