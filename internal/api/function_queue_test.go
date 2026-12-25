package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/store"
)

func TestFunctionQueueDropOnlyWhatWasShown(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	cfg := functions.TriggerConfigFromEnv(func(string) (string, bool) { return "", false })
	WithFunctionTriggers(db, cfg, nil)(rt)
	WithFunctionQueue(&functions.Queue{Store: db, Apps: db, Holds: db, Config: cfg, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})(rt)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "fn", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	enqueue := func(id string) {
		now := time.Now()
		if err := db.EnqueueFunctionInvocation(ctx, store.FunctionInvocation{ID: id, Function: "fn", Method: "POST", Path: "/", Body: []byte("private"), MaxAttempts: 3, NextAttemptAt: now, CreatedAt: now}, 0); err != nil {
			t.Fatal(err)
		}
	}
	enqueue("a")
	enqueue("b")
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	rec := do(http.MethodGet, "/api/v1/functions/fn/queue", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"waiting":2`) || strings.Contains(rec.Body.String(), "private") {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	drop := func(upTo string, n int) *httptest.ResponseRecorder {
		return do(http.MethodPost, "/api/v1/functions/fn/queue/drop", `{"up_to_id":"`+upTo+`","waiting":`+strconv.Itoa(n)+`}`)
	}
	if rec := drop("b", 1); rec.Code != http.StatusConflict {
		t.Fatalf("stale count = %d, want 409", rec.Code)
	}
	enqueue("c")
	if rec := drop("b", 2); rec.Code != http.StatusOK {
		t.Fatalf("drop = %d: %s", rec.Code, rec.Body.String())
	}
	later, err := db.GetFunctionInvocation(ctx, "c")
	if err != nil || later.Status != store.FunctionInvocationQueued {
		t.Fatalf("a call that arrived after the look must stay: %+v %v", later, err)
	}
}
