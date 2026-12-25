package functions

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type holdApps struct {
	mu        sync.Mutex
	stopped   bool
	deploying bool
}

func (h *holdApps) set(stopped bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopped = stopped
}

func (h *holdApps) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return &store.DesiredService{Name: name, Suspended: h.stopped && name == "off"}, nil
}

func (h *holdApps) GetAppSleep(context.Context, string) (store.AppSleep, error) {
	return store.AppSleep{}, nil
}

func (h *holdApps) SpendCapped(context.Context, string) (bool, error) { return false, nil }

func (h *holdApps) GetNode(context.Context, string) (*store.Node, error) { return nil, nil }

func (h *holdApps) ListRunningDeployAttempts(context.Context) ([]store.DeployAttempt, error) {
	if h.deploying {
		return []store.DeployAttempt{{ServiceName: "off"}}, nil
	}
	return nil, nil
}

func TestStoppedFunctionHoldsItsCallsWithoutBlockingOthers(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, r.Header.Get(HeaderInvocation))
	}))
	defer srv.Close()
	now := time.Now()
	for _, c := range [][2]string{{"off1", "off"}, {"off2", "off"}, {"off3", "off"}, {"ok1", "ok"}} {
		inv := store.FunctionInvocation{ID: c[0], Function: c[1], Method: "POST", Path: "/", MaxAttempts: 3, NextAttemptAt: now, CreatedAt: now}
		if err := db.EnqueueFunctionInvocation(ctx, inv, 0); err != nil {
			t.Fatal(err)
		}
	}
	apps := &holdApps{stopped: true}
	policy := DefaultQueuePolicy
	policy.HeldMax = 2
	q := &Queue{Store: db, Apps: apps, Holds: apps, Target: fixedTarget{srv.URL}, Config: testConfig(),
		Policy: func(context.Context) QueuePolicy { return policy }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	round := func() {
		q.dispatch(ctx, true)
		q.lanes.wg.Wait()
	}

	round()
	round()
	if strings.Join(got, ",") != "ok1" {
		t.Fatalf("delivered %v, want only the running function", got)
	}
	oldest, err := db.GetFunctionInvocation(ctx, "off1")
	if err != nil || oldest.Status != store.FunctionInvocationDead || !strings.Contains(oldest.LastError, "more than 2") {
		t.Fatalf("oldest over the limit = %+v err=%v", oldest, err)
	}
	held, err := db.GetFunctionInvocation(ctx, "off2")
	if err != nil || held.Status != store.FunctionInvocationQueued || held.Attempts != 0 {
		t.Fatalf("held call = %+v err=%v", held, err)
	}

	apps.set(false)
	round()
	round()
	if strings.Join(got, ",") != "ok1,off2,off3" {
		t.Fatalf("delivered %v, want the held calls once each, in order", got)
	}
}

func TestDeployHoldAndRetriedOldCallsAreNotGivenUp(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	old := time.Now().Add(-100 * time.Hour)
	enqueue := func(id string) {
		inv := store.FunctionInvocation{ID: id, Function: "off", Method: "POST", Path: "/", MaxAttempts: 3, NextAttemptAt: old, CreatedAt: old}
		if err := db.EnqueueFunctionInvocation(ctx, inv, 0); err != nil {
			t.Fatal(err)
		}
	}
	status := func(id string) string {
		inv, err := db.GetFunctionInvocation(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return inv.Status
	}
	enqueue("a")
	enqueue("b")
	apps := &holdApps{deploying: true}
	policy := DefaultQueuePolicy
	policy.HeldMax = 1
	q := &Queue{Store: db, Apps: apps, Holds: apps, Config: testConfig(),
		Policy: func(context.Context) QueuePolicy { return policy }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	q.dispatch(ctx, true)
	if status("a") != store.FunctionInvocationQueued || status("b") != store.FunctionInvocationQueued {
		t.Fatal("a deploy must not give up calls")
	}

	// A retried old call is due from now, so it gets a full wait again.
	if _, err := db.GiveUpFunctionQueue(ctx, "off", "boom", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.RetryFunctionInvocation(ctx, "a", time.Now()); err != nil {
		t.Fatal(err)
	}
	apps.deploying = false
	apps.set(true)
	q.dispatch(ctx, true)
	if status("a") != store.FunctionInvocationQueued {
		t.Fatal("a retried old call was given up again")
	}
}

func TestHardDeleteLeavesNoCallForTheNextAppOfTheName(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := store.DesiredService{Name: "fn", Image: "nginx:1", Port: 80}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, id := range []string{"inflight", "waiting"} {
		inv := store.FunctionInvocation{ID: id, Function: "fn", Method: "POST", Path: "/", MaxAttempts: 3, NextAttemptAt: now, CreatedAt: now}
		if err := db.EnqueueFunctionInvocation(ctx, inv, 0); err != nil {
			t.Fatal(err)
		}
	}
	if claimed, ok, err := db.ClaimFunctionInvocationFor(ctx, "fn", now); err != nil || !ok || claimed.ID != "inflight" {
		t.Fatalf("claim = %+v ok=%v err=%v", claimed, ok, err)
	}
	if err := db.DeleteDesiredService(ctx, "fn"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := db.SettleFunctionInvocation(ctx, "inflight", store.FunctionInvocationQueued, now, 500, "boom", now); err != nil {
		t.Fatal(err)
	}
	left, err := db.ListFunctionInvocations(ctx, "fn", "", 10)
	if err != nil || len(left) != 0 {
		t.Fatalf("calls left for the new app = %+v err=%v", left, err)
	}
}
