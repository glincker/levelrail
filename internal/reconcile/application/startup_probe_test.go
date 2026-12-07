package application

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func startupService(startupFailures int) *store.DesiredService {
	return &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{
			Startup:  &store.ServiceProbe{Path: "/startz", Interval: livenessProbeInterval, Timeout: 500 * time.Millisecond, Failures: startupFailures},
			Liveness: &store.ServiceProbe{Path: "/livez", Interval: livenessProbeInterval, Timeout: 500 * time.Millisecond, Failures: 1},
		},
	}
}

func TestController_Startup_HoldsLivenessUntilPass(t *testing.T) {
	backend := newLivenessBackend(t)
	backend.setStatus(http.StatusServiceUnavailable)
	rt := newFakeRuntime(backend.port(t))
	desired := startupService(50)
	rt.seed(ContainerName("web", desired.Image, ""), true)

	c := New("web", &fakeStore{svc: desired}, rt)
	for range 3 {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		settle()
	}
	if got := backend.callsFor("/livez"); got != 0 {
		t.Fatalf("liveness requests = %d, want 0 while startup has not passed", got)
	}
	if rt.stopCalls != 0 {
		t.Fatalf("stopCalls = %d, want 0: a slow start must not be restarted by liveness", rt.stopCalls)
	}

	backend.setStatus(http.StatusOK)
	for range 2 {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		settle()
	}
	if got := backend.callsFor("/livez"); got == 0 {
		t.Fatal("liveness never ran after the startup probe passed")
	}
}

func TestController_Startup_BudgetExhaustedRestarts(t *testing.T) {
	backend := newLivenessBackend(t)
	backend.setStatus(http.StatusServiceUnavailable)
	rt := newFakeRuntime(backend.port(t))
	desired := startupService(2)
	rt.seed(ContainerName("web", desired.Image, ""), true)

	c := New("web", &fakeStore{svc: desired}, rt)
	var restarted bool
	for range 4 {
		_, _ = c.Reconcile(context.Background())
		settle()
		if rt.stopCalls > 0 {
			restarted = true
			break
		}
	}
	if !restarted {
		t.Fatal("a startup probe that never passes must restart the container")
	}
	if got := backend.callsFor("/livez"); got != 0 {
		t.Fatalf("liveness requests = %d, want 0", got)
	}
}
