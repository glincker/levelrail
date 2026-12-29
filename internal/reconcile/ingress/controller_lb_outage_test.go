package ingress

import (
	"context"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestController_LoadBalancer_KeepsLocalPoolWhenEngineDoesNotAnswer(t *testing.T) {
	ctx := context.Background()
	svc := lbService(2)
	rt := &engineDown{fakeRuntime: newFakeRuntime()}
	rt.seedRunning(replicaName(svc, 0), 30000)
	rt.seedRunning(replicaName(svc, 1), 30001)
	shared := NewRemoteDials(nil)
	src := fakeLBSource{configs: map[string]string{"web": `{}`}}
	pass := func() *fakeApplier {
		applier := &fakeApplier{}
		c := New(&fakeStore{services: []store.DesiredService{svc}}, rt, applier, WithLogger(slog.New(slog.DiscardHandler)),
			WithLoadBalancers(src, nil), WithRemoteDials(shared))
		if _, err := c.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		return applier
	}
	pass()

	rt.down = true
	if rp := proxyHandler(t, pass()); len(rp.Upstreams) != 2 {
		t.Fatalf("upstreams during outage = %+v, want the last known pool", rp.Upstreams)
	}

	// An answer that nothing runs drops the saved pool, so a later outage cannot revive it.
	rt.down = false
	rt.seedStopped(replicaName(svc, 0))
	rt.seedStopped(replicaName(svc, 1))
	pass()
	rt.down = true
	if routes := pass().routes(t); len(routes) != 0 {
		t.Fatalf("freed ports were routed again: %+v", routes)
	}
}
