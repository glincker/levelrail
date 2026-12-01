package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestFailedBearerThrottle_429AfterBudgetValidTokenStillWorks(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	l := rt.failedAuth()
	l.source, l.ratePerMinute = nil, 3

	const good = "rl-good-token" //nolint:gosec // fake fixture
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "tok_fa", Name: "fa", TokenHash: hashToken(good), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	do := func(tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
		req.RemoteAddr = "203.0.113.9:1234"
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	for i := 0; i < 3; i++ {
		if rec := do("rl-bad-" + string(rune('a'+i))); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i, rec.Code)
		}
	}
	rec := do("rl-bad-z")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("status = %d retry-after %q, want 429 with header", rec.Code, rec.Header().Get("Retry-After"))
	}
	if rec := do(good); rec.Code != http.StatusOK {
		t.Fatalf("valid token status = %d, want 200", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	req.RemoteAddr = "198.51.100.7:1"
	req.Header.Set("Authorization", "Bearer rl-bad-q")
	out := httptest.NewRecorder()
	rt.Handler().ServeHTTP(out, req)
	if out.Code != http.StatusUnauthorized {
		t.Fatalf("other address status = %d, want 401", out.Code)
	}
}
