package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestWebhookGate_FullGateRejectsThenWakes(t *testing.T) {
	var g webhookGate
	ctx := context.Background()
	if !g.acquire(ctx, "a", 1, 1, 0) {
		t.Fatal("first acquire failed")
	}
	if g.acquire(ctx, "a", 1, 1, 0) {
		t.Fatal("second acquire passed a full gate without waiting")
	}
	got := make(chan bool, 1)
	go func() { got <- g.acquire(ctx, "a", 1, 1, 5*time.Second) }()
	time.Sleep(10 * time.Millisecond)
	g.release("a")
	select {
	case ok := <-got:
		if !ok {
			t.Fatal("queued acquire did not get the freed slot")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued acquire never woke")
	}
	if g.acquire(ctx, "a", 1, 1, 20*time.Millisecond) {
		t.Fatal("acquire passed while the slot is held")
	}
}

func TestWebhookGate_OneAddressCannotHoldEverySlot(t *testing.T) {
	var g webhookGate
	ctx := context.Background()
	limit := 8
	per := webhookPerIPLimit(0, limit)
	if per != 2 {
		t.Fatalf("auto per address share = %d, want 2 for a limit of 8", per)
	}
	held := 0
	for range limit {
		if g.acquire(ctx, "10.0.0.9", limit, per, 0) {
			held++
		}
	}
	if held != per {
		t.Fatalf("one address took %d slots, want its share of %d", held, per)
	}
	if !g.acquire(ctx, "192.0.2.1", limit, per, 0) {
		t.Fatal("a second address was refused while slots were free")
	}
	g.release("10.0.0.9")
	if !g.acquire(ctx, "10.0.0.9", limit, per, 0) {
		t.Fatal("the first address could not reuse its freed slot")
	}
	if webhookRetryAfterSeconds(2500*time.Millisecond) != 3 || webhookRetryAfterSeconds(0) != 1 {
		t.Fatal("Retry-After must follow the queue wait, rounded up, at least 1")
	}
}

func TestWebhookGateMiddleware_429WhenFull(t *testing.T) {
	t.Setenv("APP_API_WEBHOOK_MAX_CONCURRENT", "1")
	t.Setenv("APP_API_WEBHOOK_QUEUE_WAIT_MS", "0")
	rt, _ := newTestRouter(t)
	hold, entered := make(chan struct{}), make(chan struct{}, 1)
	h := rt.webhookGateMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/webhooks/github/a" {
			entered <- struct{}{}
			<-hold
		}
		w.WriteHeader(http.StatusOK)
	}))
	done := make(chan struct{})
	go func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/a", nil))
		close(done)
	}()
	<-entered
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/hooks/pipeline/x/y", nil))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("full gate: got %d retry-after %q, want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("non webhook route was gated: %d", rec.Code)
	}
	close(hold)
	<-done
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/github-app/webhook", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("freed gate: got %d", rec.Code)
	}
}

func TestVisibleServices_NoCopyWhenAllReadable(t *testing.T) {
	svcs := make([]store.DesiredService, 3)
	svcs[0].Name, svcs[1].Name, svcs[2].Name = "a", "b", "c"
	all := visibleServices(svcs, func(string) bool { return true })
	if &all[0] != &svcs[0] {
		t.Fatal("all readable rows were copied")
	}
	some := visibleServices(svcs, func(n string) bool { return n != "b" })
	if len(some) != 2 || some[0].Name != "a" || some[1].Name != "c" || svcs[1].Name != "b" {
		t.Fatalf("filtered rows wrong or input mutated: %+v %+v", some, svcs)
	}
}
