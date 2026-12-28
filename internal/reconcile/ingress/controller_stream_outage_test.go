package ingress

import (
	"context"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestDialForStreamPort_KeepsLastBackendWhenEngineDoesNotAnswer(t *testing.T) {
	ctx := context.Background()
	svc := store.DesiredService{Name: "pg", Image: "postgres:16", Port: 5432}
	name := application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)
	rt := &engineDown{fakeRuntime: newFakeRuntime()}
	rt.seedRunning(name, 34567)
	port := rt.containers[name].Ports[0].ContainerPort
	shared := NewRemoteDials(nil)
	dial := func() (string, bool) {
		c := New(&fakeStore{}, rt, &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)), WithRemoteDials(shared))
		return c.dialForStreamPort(ctx, &svc, port)
	}
	if got, ok := dial(); !ok || got != "127.0.0.1:34567" {
		t.Fatalf("healthy dial = %q, %t", got, ok)
	}

	rt.down = true
	if got, ok := dial(); !ok || got != "127.0.0.1:34567" {
		t.Fatalf("dial during outage = %q, %t, want the last known backend", got, ok)
	}

	// An answer that nothing runs drops the saved port, so a later outage cannot revive it.
	rt.down = false
	rt.seedStopped(name)
	if got, ok := dial(); ok {
		t.Fatalf("stopped container dialed %q", got)
	}
	rt.down = true
	if got, ok := dial(); ok {
		t.Fatalf("freed port dialed again: %q", got)
	}
}
