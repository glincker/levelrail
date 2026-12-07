package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoadShedCapReturns429AndSparesWrites(t *testing.T) {
	var s loadShedder
	limits := func(context.Context) shedLimits {
		return shedLimits{maxInflight: 1, queue: 1, wait: 50 * time.Millisecond}
	}
	hold := make(chan struct{})
	entered := make(chan struct{}, 4)
	h := loadShedMiddleware(&s, limits, func(*http.Request) bool { return true })(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-hold
		w.WriteHeader(http.StatusOK)
	}))
	go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil))
	<-entered

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), errCodeOverloaded) {
		t.Fatalf("want 429 overloaded with Retry-After, got %d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}

	w := httptest.NewRecorder()
	go func() { time.Sleep(10 * time.Millisecond); close(hold) }()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/apps", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("writes must not be shed, got %d", w.Code)
	}
}

func TestLoadShedUnauthenticatedFloodTakesNoSlot(t *testing.T) {
	var s loadShedder
	limits := func(context.Context) shedLimits {
		return shedLimits{maxInflight: 1, queue: 0, wait: 10 * time.Millisecond}
	}
	hold := make(chan struct{})
	entered := make(chan struct{}, 8)
	authed := func(r *http.Request) bool { return r.Header.Get("Authorization") != "" }
	h := loadShedMiddleware(&s, limits, authed)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		entered <- struct{}{}
		<-hold
		w.WriteHeader(http.StatusOK)
	}))
	// Anonymous requests pass through to be rejected by auth, never as 429.
	for range 5 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("want 401 from auth, got %d", rec.Code)
		}
	}
	if s.inflight != 0 {
		t.Fatalf("unauthenticated requests held %d slots", s.inflight)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	req.Header.Set("Authorization", "Bearer tok-fake")
	go h.ServeHTTP(httptest.NewRecorder(), req)
	<-entered
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil))
	close(hold)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request must not be shed while the slot is full, got %d", rec.Code)
	}
}
