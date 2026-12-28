package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSelfRotateLimits(t *testing.T) {
	rt, db, cookie := newGraceRouter(t)
	// Agent access is off by default; turn it on so the rotate rule itself is what refuses.
	if err := db.UpdateAIControlSettings(context.Background(), store.AIControlModeOperate, []string{store.EnvironmentKindDev}, "test"); err != nil {
		t.Fatal(err)
	}
	reader := mintTokenBody(t, rt, cookie, `{"name":"reader","abilities":["read"],"expires_in_days":30}`)
	soon := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	setTokenTimes(t, db, "reader", soon, nil)
	// An old creation date makes the carried lifetime long, so only the cap keeps the expiry.
	created := time.Now().Add(-28 * 24 * time.Hour)
	for table, at := range map[string]any{"api_tokens": created.UTC().Format(time.RFC3339Nano), "theauth_api_tokens": created.UnixMicro()} {
		if _, err := db.ExecContext(context.Background(), "UPDATE "+table+" SET created_at = ? WHERE name = ?", at, "reader"); err != nil {
			t.Fatal(err)
		}
	}
	agent := mintTokenBody(t, rt, cookie, `{"name":"bot","abilities":["read"],"agent":{"name":"bot"}}`)

	self := func(tok createTokenResponse) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/tokens/"+tok.ID+"/rotate", nil)
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	rec := self(reader)
	var out rotateTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("reader rotate = %d %s", rec.Code, rec.Body.String())
	}
	if out.ExpiresAt == nil || out.ExpiresAt.After(soon) {
		t.Fatalf("read token gained lifetime: %v, want at most %v", out.ExpiresAt, soon)
	}
	if rec := self(agent); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "cannot rotate") {
		t.Fatalf("named agent self rotate = %d %s, want 403", rec.Code, rec.Body.String())
	}
}
