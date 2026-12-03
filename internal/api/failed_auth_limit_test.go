package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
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

func TestFailedBearerLimit_LiveSettingReachesLimiter(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if code := putLimit(t, rt, cookie, runtimesettings.KeyAPIRateLimitFailedAuth, "5"); code != http.StatusOK {
		t.Fatalf("put failed auth rpm = %d", code)
	}
	l := rt.failedAuth()
	for i := 0; i < 5; i++ {
		if ok, _ := l.allow("k"); !ok {
			t.Fatalf("attempt %d refused under the saved budget of 5", i+1)
		}
	}
	if ok, _ := l.allow("k"); ok {
		t.Fatal("attempt 6 passed although the saved budget is 5")
	}
}

func TestFailedBearerThrottle_AuditsOncePerAddress(t *testing.T) {
	rt, _ := newTestRouter(t)
	l := rt.failedAuth()
	l.source, l.ratePerMinute = nil, 1
	for i := 0; i < 4; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
		req.RemoteAddr = "203.0.113.50:1"
		req.Header.Set("Authorization", "Bearer rl-bad-token")
		rt.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
	entries, err := rt.auditLog.ListAuditEntries(context.Background(), 10, nil, store.AuditEntryFilter{Action: auditFailedAuthThrottled})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(entries))
	}
	if blob := fmt.Sprintf("%+v", entries[0]); strings.Contains(blob, "rl-bad-token") {
		t.Fatalf("audit row leaks the presented token: %s", blob)
	}
}

func TestFailedBearerThrottle_FeedsAnomalyOnceWithoutToken(t *testing.T) {
	rt, _ := newTestRouter(t)
	l := rt.failedAuth()
	l.source, l.ratePerMinute = nil, 1
	const secret = "rl-secretvalue-zzz" //nolint:gosec // fake fixture
	for i := 0; i < 4; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
		req.RemoteAddr = "203.0.113.50:9"
		req.Header.Set("Authorization", "Bearer "+secret)
		rt.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
	ev := rt.sec.failures.recent(time.Now())
	if len(ev) != 1 || ev[0].Kind != anomalyKindBearerIP || ev[0].Subject != "203.0.113.50" {
		t.Fatalf("events = %+v, want one bearer_ip entry for the address", ev)
	}
	if strings.Contains(fmt.Sprintf("%+v", ev), "secretvalue") {
		t.Fatal("anomaly entry contains token text")
	}
}
