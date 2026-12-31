package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestIdempotencyKey_ReplaysAndDetectsConflict(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	body := `{"name":"idem","image":"levelrail/web:1","port":3000}`

	do := func(key, payload string) *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", payload)
		if key != "" {
			req.Header.Set(headerIdempotencyKey, key)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}

	first := do("k1", body)
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d, body = %s", first.Code, first.Body.String())
	}
	replay := do("k1", body)
	if replay.Code != http.StatusCreated || replay.Header().Get(headerIdempotentReplayed) != "true" {
		t.Fatalf("replay status = %d replayed = %q, want 201 true", replay.Code, replay.Header().Get(headerIdempotentReplayed))
	}
	if replay.Body.String() != first.Body.String() {
		t.Errorf("replay body differs from first response")
	}
	if got := do("k1", `{"name":"other","image":"levelrail/web:1","port":3000}`); got.Code != http.StatusUnprocessableEntity {
		t.Errorf("changed body status = %d, want 422", got.Code)
	}
	if got := do("", body); got.Code != http.StatusConflict {
		t.Errorf("no key duplicate status = %d, want 409", got.Code)
	}
}

func TestPageSlice(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	tests := []struct {
		query string
		want  []int
	}{
		{"", []int{1, 2, 3, 4, 5}},
		{"limit=2", []int{1, 2}},
		{"limit=2&offset=3", []int{4, 5}},
		{"offset=99", []int{}},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		got := pageQuery(rec, httptest.NewRequest(http.MethodGet, "/x?"+tc.query, nil), items)
		if len(got) != len(tc.want) {
			t.Errorf("%q: got %v, want %v", tc.query, got, tc.want)
		}
		if rec.Header().Get("X-Total-Count") != "5" {
			t.Errorf("%q: X-Total-Count = %q", tc.query, rec.Header().Get("X-Total-Count"))
		}
	}
}

func TestIdempotency_PromoteAndRollbackRoutesReplay(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	seedPromotionFixture(t, db)
	seedTarget(t, db, store.DeployAttempt{ID: "dep_old", Image: "nginx:1", ImageDigest: "sha256:aaa", DigestReason: store.DigestReasonResolved})
	for _, tc := range []struct{ path, payload string }{
		{"/api/v1/apps/web-staging/promote", `{"to":"env_prod","confirm":true}`},
		{"/api/v1/apps/web/deploys/dep_old/rollback", `{}`},
	} {
		do := func() *httptest.ResponseRecorder {
			req := authedRequest(t, cookie, http.MethodPost, tc.path, tc.payload)
			req.Header.Set(headerIdempotencyKey, "route-key"+tc.path)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			return rec
		}
		first, second := do(), do()
		if first.Code != http.StatusAccepted {
			t.Errorf("%s: first = %d %s, want 202", tc.path, first.Code, first.Body.String())
		}
		if first.Header().Get(headerIdempotentReplayed) != "" {
			t.Errorf("%s: first call marked replayed", tc.path)
		}
		if second.Header().Get(headerIdempotentReplayed) != "true" || second.Code != first.Code {
			t.Errorf("%s: second = %d replayed %q, want %d true", tc.path, second.Code, second.Header().Get(headerIdempotentReplayed), first.Code)
		}
	}
}

func TestIdempotent_RunsHandlerOnceForRepeatedKey(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	runs := 0
	h := rt.idempotent(func(w http.ResponseWriter, _ *http.Request) {
		runs++
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"run":1}`))
	})
	for i := 0; i < 3; i++ {
		req := authedRequest(t, cookie, http.MethodPost, "/x", `{}`)
		req.Header.Set(headerIdempotencyKey, "once")
		h(httptest.NewRecorder(), req)
	}
	if runs != 1 {
		t.Errorf("handler ran %d times, want 1", runs)
	}
	for i := 0; i < 2; i++ {
		h(httptest.NewRecorder(), authedRequest(t, cookie, http.MethodPost, "/x", `{}`))
	}
	if runs != 3 {
		t.Errorf("keyless calls: runs = %d, want 3", runs)
	}
}

func TestIdempotent_FailedRequestIsNotReplayed(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	runs := 0
	h := rt.idempotent(func(w http.ResponseWriter, _ *http.Request) {
		runs++
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":"image pull failed"}`))
	})
	for i := 0; i < 2; i++ {
		req := authedRequest(t, cookie, http.MethodPost, "/x", `{}`)
		req.Header.Set(headerIdempotencyKey, "failed")
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Header().Get(headerIdempotentReplayed) != "" {
			t.Fatalf("attempt %d replayed a failed response", i)
		}
	}
	if runs != 2 {
		t.Errorf("handler ran %d times, want 2 (a failure must be retried)", runs)
	}
}

// A refusal that depends on mutable state is never replayed: after the state
// changes the same request under the same key must execute.
func TestIdempotent_StateDependentRefusalsAreNotReplayed(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	for _, refusal := range []int{
		http.StatusLocked, http.StatusConflict, http.StatusPreconditionFailed, http.StatusPreconditionRequired,
		http.StatusUnprocessableEntity, http.StatusTooManyRequests, http.StatusServiceUnavailable,
	} {
		frozen := true
		h := rt.idempotent(func(w http.ResponseWriter, _ *http.Request) {
			if frozen {
				w.WriteHeader(refusal)
				return
			}
			w.WriteHeader(http.StatusAccepted)
		})
		send := func() *httptest.ResponseRecorder {
			req := authedRequest(t, cookie, http.MethodPost, "/x", `{}`)
			req.Header.Set(headerIdempotencyKey, "refused-"+http.StatusText(refusal))
			rec := httptest.NewRecorder()
			h(rec, req)
			return rec
		}
		if got := send(); got.Code != refusal {
			t.Fatalf("%d: first = %d", refusal, got.Code)
		}
		frozen = false
		got := send()
		if got.Code != http.StatusAccepted || got.Header().Get(headerIdempotentReplayed) != "" {
			t.Errorf("%d: retry after the state changed = %d replayed %q, want an executed 202", refusal, got.Code, got.Header().Get(headerIdempotentReplayed))
		}
	}
}
