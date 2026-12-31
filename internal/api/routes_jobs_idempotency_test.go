package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
)

type oneShotCountingRunner struct {
	*fakeScheduledTaskRunner
	attempts chan struct{}
}

func (r oneShotCountingRunner) RunAttempt(context.Context, store.ScheduledTask) (scheduledtask.AttemptOutcome, error) {
	r.attempts <- struct{}{}
	return scheduledtask.AttemptOutcome{Status: store.ScheduledTaskStatusSuccess}, nil
}

func postWithKey(t *testing.T, rt *Router, cookie *http.Cookie, path, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := authedRequest(t, cookie, http.MethodPost, path, body)
	req.Header.Set(headerIdempotencyKey, key)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func assertReplayed(t *testing.T, first, second *httptest.ResponseRecorder, status int) {
	t.Helper()
	if first.Code != status {
		t.Fatalf("first status = %d, want %d, body = %s", first.Code, status, first.Body.String())
	}
	if second.Code != status || second.Header().Get(headerIdempotentReplayed) != "true" || second.Body.String() != first.Body.String() {
		t.Fatalf("second = %d replayed %q body %s, want replay of %s", second.Code, second.Header().Get(headerIdempotentReplayed), second.Body.String(), first.Body.String())
	}
}

func TestIdempotency_JobRunsStartOnce(t *testing.T) {
	runner := oneShotCountingRunner{fakeScheduledTaskRunner: newFakeScheduledTaskRunner(), attempts: make(chan struct{}, 8)}
	rt, db := newTestRouterWithScheduledTaskRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "idemjobs")

	body := `{"app":"idemjobs","command":["true"]}`
	first := postWithKey(t, rt, cookie, "/api/v1/jobs/runs", body, "oneshot-1")
	assertReplayed(t, first, postWithKey(t, rt, cookie, "/api/v1/jobs/runs", body, "oneshot-1"), http.StatusAccepted)
	<-runner.attempts

	now := store.ScheduledTask{ID: "sct_idem", ServiceName: "idemjobs", Command: []string{"true"}, Schedule: "@yearly"}
	if err := db.SaveScheduledTask(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/apps/idemjobs/jobs/sct_idem/run"
	first = postWithKey(t, rt, cookie, path, "", "run-1")
	assertReplayed(t, first, postWithKey(t, rt, cookie, path, "", "run-1"), http.StatusAccepted)
	runner.waitForCall(t)

	runner.mu.Lock()
	defer runner.mu.Unlock()
	if len(runner.calls) != 1 || len(runner.attempts) != 0 {
		t.Errorf("runs = %d, extra one-shot attempts = %d, want 1 and 0", len(runner.calls), len(runner.attempts))
	}
}
