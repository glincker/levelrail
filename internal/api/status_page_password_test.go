package api

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestStatusPage_PasswordCoversEveryPublicView(t *testing.T) {
	rt, _, cookie := newStatusRouter(t, 1000)
	put := func(body string) string {
		t.Helper()
		rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("save = %d, body = %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	get := func(path, password string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if password != "" {
			req.SetBasicAuth("anyone", password)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}

	saved := put(`{"enabled":true,"title":"Acme","password":"correct horse"}`)
	if !strings.Contains(saved, `"has_password":true`) || strings.Contains(saved, "$2") || strings.Contains(saved, "correct horse") {
		t.Fatalf("settings response = %s", saved)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":true,"password":"short"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("short password = %d, want 400", rec.Code)
	}
	for _, path := range []string{"/public/status", "/public/status.json", "/public/status.rss", "/public/status.atom",
		"/public/status/history", "/public/status/incidents/x", "/public/status/badge.svg"} {
		if rec := get(path, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without password = %d, want 401", path, rec.Code)
		}
	}
	rec := get("/public/status", "correct horse")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("with password = %d, cache = %q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// A save that does not mention the password keeps it.
	put(`{"enabled":true,"title":"Acme 2"}`)
	if rec := get("/public/status", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("after unrelated save = %d, want 401", rec.Code)
	}

	limited := false
	for range statusPasswordPerMinute + 1 {
		if get("/public/status", "wrong password").Code == http.StatusTooManyRequests {
			limited = true
		}
	}
	if !limited {
		t.Error("guesses were never rate limited")
	}

	put(`{"enabled":true,"password":""}`)
	if rec := get("/public/status", ""); rec.Code != http.StatusOK {
		t.Errorf("after removal = %d, want 200", rec.Code)
	}
}

// heldStatusStore stops the first settings read after it loaded, so a second save can overlap it.
type heldStatusStore struct {
	StatusPageStore
	once          sync.Once
	read, release chan struct{}
}

func (s *heldStatusStore) GetStatusPageSettings(ctx context.Context) (store.StatusPageSettings, error) {
	got, err := s.StatusPageStore.GetStatusPageSettings(ctx)
	first := false
	s.once.Do(func() { first = true })
	if first {
		close(s.read)
		<-s.release
	}
	return got, err
}

func TestStatusPage_OverlappingSaveKeepsThePassword(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 1000)
	held := &heldStatusStore{StatusPageStore: rt.statusPage, read: make(chan struct{}), release: make(chan struct{})}
	rt.statusPage = held
	handler := rt.Handler()
	put := func(body string) chan int {
		req := authedRequest(t, cookie, http.MethodPut, "/api/v1/status-page", body)
		done := make(chan int, 1)
		go func() {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			done <- rec.Code
		}()
		return done
	}

	title := put(`{"enabled":true,"title":"Renamed"}`)
	<-held.read
	password := put(`{"enabled":true,"title":"Acme","password":"correct horse battery"}`)
	passwordCode := 0
	select {
	case passwordCode = <-password:
	case <-time.After(500 * time.Millisecond):
	}
	close(held.release)
	if code := <-title; code != http.StatusOK {
		t.Fatalf("title save = %d", code)
	}
	if passwordCode == 0 {
		passwordCode = <-password
	}
	if passwordCode != http.StatusOK {
		t.Fatalf("password save = %d", passwordCode)
	}

	got, err := db.GetStatusPageSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.PasswordHash == "" {
		t.Fatal("an overlapping save removed the page password")
	}
}

func TestStatusPasswordCacheKeyIsKeyedPerProcess(t *testing.T) {
	var a, b statusPasswordGate
	key := a.cacheKey("hash", "correct horse")
	if key != a.cacheKey("hash", "correct horse") {
		t.Error("same input gave two keys, so the cache never hits")
	}
	if key == a.cacheKey("hash", "wrong horse") || key == a.cacheKey("other hash", "correct horse") {
		t.Error("different input gave the same key")
	}
	if key == b.cacheKey("hash", "correct horse") {
		t.Error("key does not depend on a per process secret")
	}
	if key == sha256.Sum256([]byte("hash\x00correct horse")) {
		t.Error("key is a bare digest of the password")
	}
}
