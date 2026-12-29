package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestSkippedMonitorIsNotProbedAndClearsDown(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	for _, state := range []string{StateAppStopped, StateAppAsleep} {
		t.Run(state, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.WriteHeader(http.StatusBadGateway)
			}))
			defer srv.Close()

			reason := ""
			var events []Transition
			var forgotten []string
			cfg := testConfig()
			cfg.ConfirmFailures = 1
			svc := New(Options{Config: cfg, Store: &memStore{ResultSink: nopSink{}, mons: map[string]Monitor{}},
				Notify:   func(tr Transition) { events = append(events, tr) },
				OnDelete: func(id string) { forgotten = append(forgotten, id) },
				Skip:     func(context.Context, Monitor) string { return reason }})
			m := httpMon(srv.URL)
			ctx := context.Background()

			svc.probe(ctx, m)
			if svc.State(m.ID) != StateDown || len(events) != 1 || hits.Load() != 1 {
				t.Fatalf("running app is judged as before: %s %v %d", svc.State(m.ID), events, hits.Load())
			}
			reason = state
			svc.probe(ctx, m)
			svc.probe(ctx, m)
			if hits.Load() != 1 || len(events) != 1 {
				t.Fatalf("skipped monitor must send no probe and no transition: %d %v", hits.Load(), events)
			}
			if got := svc.Status(m.ID); got.State != state || got.FailStreak != 0 {
				t.Fatalf("status = %+v, want %s", got, state)
			}
			if len(forgotten) == 0 || forgotten[0] != m.ID {
				t.Fatalf("alert state must clear, got %v", forgotten)
			}
			reason = ""
			svc.probe(ctx, m)
			if hits.Load() != 2 || svc.State(m.ID) != StateDown || len(events) != 2 {
				t.Fatalf("probing must resume from a clean state: %d %s %v", hits.Load(), svc.State(m.ID), events)
			}
		})
	}
}

func TestSkipNeverTouchesHeartbeats(t *testing.T) {
	var events []Transition
	svc, _, m := newHBService(t, &events)
	svc.skipFn = func(context.Context, Monitor) string {
		t.Fatal("heartbeat monitors are not skippable")
		return ""
	}
	svc.probe(context.Background(), m)
}
