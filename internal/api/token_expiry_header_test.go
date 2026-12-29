package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestTokenExpiryHeader(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	cookie := loginTestSession(t, rt, db)
	mint := func(name, days string) string {
		body := `{"name":"` + name + `","abilities":["read"]` + days + `}`
		code, tok := mintToken(t, rt, cookie, body)
		if code != http.StatusCreated {
			t.Fatalf("mint %s = %d", name, code)
		}
		return tok.Token
	}
	age := func(name string, lifetime, left time.Duration) {
		t.Helper()
		setTokenTimes(t, db, name, time.Now().Add(left), nil)
		created := time.Now().Add(left - lifetime)
		ctx := context.Background()
		if _, err := db.ExecContext(ctx, `UPDATE api_tokens SET created_at = ? WHERE name = ?`, created.UTC().Format(time.RFC3339Nano), name); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE theauth_api_tokens SET created_at = ? WHERE name = ?`, created.UnixMicro(), name); err != nil {
			t.Fatal(err)
		}
	}
	never := mint("never", "")
	short := mint("short", `,"expires_in_days":2`)
	far := mint("far", `,"expires_in_days":90`)
	near := mint("near", `,"expires_in_days":90`)
	age("near", 90*24*time.Hour, 48*time.Hour)
	// lifetime under the widest window: the next narrower one applies
	medium := mint("medium", `,"expires_in_days":10`)
	age("medium", 10*24*time.Hour, 72*time.Hour)

	call := func(method, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/apps", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if got := call(http.MethodGet, near).Header().Get(headerTokenExpires); got == "" {
		t.Error("near expiry: header missing")
	}
	if got := call(http.MethodGet, medium).Header().Get(headerTokenExpires); got == "" {
		t.Error("ten day token near expiry: header missing")
	}
	for name, tok := range map[string]string{"no expiry": never, "short lived": short, "far off": far} {
		rec := call(http.MethodGet, tok)
		if rec.Code != http.StatusOK || rec.Header().Get(headerTokenExpires) != "" {
			t.Errorf("%s: code %d header %q", name, rec.Code, rec.Header().Get(headerTokenExpires))
		}
	}
	if rec := call(http.MethodPost, near); rec.Code != http.StatusForbidden || rec.Header().Get(headerTokenExpires) != "" {
		t.Errorf("rejected: code %d header %q", rec.Code, rec.Header().Get(headerTokenExpires))
	}
}
