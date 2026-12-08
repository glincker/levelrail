package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestCreateToken_TTLCap(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if rec := rsDo(t, rt, cookie, http.MethodPut, rsBase+"/"+runtimesettings.KeyTokensMaxTTL, `{"value":"1h"}`); rec.Code != http.StatusOK {
		t.Fatalf("set cap = %d %s", rec.Code, rec.Body.String())
	}

	code, got := mintToken(t, rt, cookie, `{"name":"ok","abilities":["read"],"ttl":"15m"}`)
	if code != http.StatusCreated || got.ExpiresAt == nil {
		t.Fatalf("ttl within cap = %d %+v", code, got)
	}
	if d := time.Until(*got.ExpiresAt); d < 14*time.Minute || d > 16*time.Minute {
		t.Fatalf("lifetime = %s, want about 15m", d)
	}

	rec := rsDo(t, rt, cookie, http.MethodPost, "/api/v1/auth/tokens", `{"name":"long","abilities":["read"],"ttl":"2h"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeTokenTTLTooLong) {
		t.Fatalf("ttl above cap = %d %s, want typed refusal", rec.Code, rec.Body.String())
	}
	rec = rsDo(t, rt, cookie, http.MethodPost, "/api/v1/auth/tokens", `{"name":"mix","abilities":["read"],"ttl":"5m","expires_in_days":3}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ttl with days = %d, want 400", rec.Code)
	}
}
