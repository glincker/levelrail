package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/autoscale"
	"github.com/glincker/levelrail/internal/store"
)

func TestAutoscaleAttention_RaiseAndClear(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	policy := autoscale.Policy{App: "web", Metric: "cpu_percent", Target: 70, MinReplicas: 1, MaxReplicas: 3}
	if err := db.SaveAutoscalePolicy(ctx, policy, autoscale.Event{App: "web", At: now.Add(-2 * time.Hour)}, now); err != nil {
		t.Fatal(err)
	}
	save := func(reason string, at time.Time) {
		t.Helper()
		st := autoscale.State{App: "web", Current: 1, Desired: 1, Reason: reason, Message: "no room", UpdatedAt: now}
		if err := db.SaveAutoscaleState(ctx, st, []autoscale.Event{{App: "web", Kind: autoscale.EventHeld, Reason: reason, At: at}}); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	items := func() int { return len(rt.autoscaleAttentionItems(req, []string{AbilityRoot}, now)) }
	save(autoscale.ReasonNoCapacity, now.Add(-time.Minute))
	if n := items(); n != 0 {
		t.Fatalf("fresh hold raised %d", n)
	}
	// History is read in insert order, so another reason ends the fresh streak first.
	save(autoscale.ReasonWithinTarget, now)
	save(autoscale.ReasonNoCapacity, now.Add(-time.Hour))
	if n := items(); n != 1 {
		t.Fatalf("stuck raised %d", n)
	}
	save(autoscale.ReasonWithinTarget, now)
	if n := items(); n != 0 {
		t.Fatalf("after recovery raised %d", n)
	}
	save(autoscale.ReasonNoCapacity, now.Add(-time.Hour))
	if err := db.SuspendServiceForNap(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if n := items(); n != 0 {
		t.Fatalf("suspended app raised %d", n)
	}
}

func TestAutoscaleStuckSince_FailingWritesKeepTheStreak(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 1, 1, 0, m, 0, 0, time.UTC) }
	failed := func(m int) autoscale.Event {
		return autoscale.Event{Kind: autoscale.EventFailed, Reason: autoscale.ReasonScaleFailed, At: at(m)}
	}
	scaled := func(m int) autoscale.Event { return autoscale.Event{Kind: autoscale.EventScaledUp, At: at(m)} }
	events := []autoscale.Event{failed(20), scaled(20), failed(10), scaled(10), scaled(0)}
	if got := autoscaleStuckSince(events, autoscale.ReasonScaleFailed); !got.Equal(at(10)) {
		t.Fatalf("since = %v, want %v", got, at(10))
	}
}
