package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func tokenNetReq(token, remote, xff string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	return req
}

func serveTokenNet(rt *Router, req *http.Request) (int, string) {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body.Code
}

func TestTokenNetworks_EnforcedPerAddressFamily(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"ci","abilities":["read"],"allowed_networks":["203.0.113.0/24","2001:db8::/32","198.51.100.9"]}`)
	if len(tok.AllowedNetworks) != 3 || tok.AllowedNetworks[2] != "198.51.100.9/32" {
		t.Fatalf("networks not normalized: %v", tok.AllowedNetworks)
	}
	cases := []struct {
		name, remote string
		want         int
		code         string
	}{
		{"v4 inside", "203.0.113.50:4000", http.StatusOK, ""},
		{"single address inside", "198.51.100.9:4000", http.StatusOK, ""},
		{"v6 inside", "[2001:db8::7]:4000", http.StatusOK, ""},
		{"v4 outside", "192.0.2.1:4000", http.StatusForbidden, errCodeTokenIPNotAllowed},
		{"v6 outside", "[2001:db9::1]:4000", http.StatusForbidden, errCodeTokenIPNotAllowed},
		{"v4 mapped into v6 inside", "[::ffff:203.0.113.5]:4000", http.StatusOK, ""},
	}
	for _, c := range cases {
		code, got := serveTokenNet(rt, tokenNetReq(tok.Token, c.remote, ""))
		if code != c.want || got != c.code {
			t.Errorf("%s: %d %q, want %d %q", c.name, code, got, c.want, c.code)
		}
	}
}

func TestTokenNetworks_ForwardedForOnlyFromTrustedProxy(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"ci","abilities":["read"],"allowed_networks":["203.0.113.0/24"]}`)

	// An untrusted peer cannot claim an inside address.
	if code, got := serveTokenNet(rt, tokenNetReq(tok.Token, "192.0.2.1:4000", "203.0.113.5")); code != http.StatusForbidden || got != errCodeTokenIPNotAllowed {
		t.Fatalf("spoofed header honored: %d %q", code, got)
	}
	// A trusted proxy (loopback) vouches for the real client.
	if code, _ := serveTokenNet(rt, tokenNetReq(tok.Token, "127.0.0.1:443", "203.0.113.5")); code != http.StatusOK {
		t.Fatalf("trusted proxy client refused: %d", code)
	}
	// Behind a trusted proxy the real client is outside, whatever the left-most entry says.
	if code, _ := serveTokenNet(rt, tokenNetReq(tok.Token, "127.0.0.1:443", "203.0.113.5, 192.0.2.77")); code != http.StatusForbidden {
		t.Fatalf("spoofed left-most hop honored: %d", code)
	}
	if code, _ := serveTokenNet(rt, tokenNetReq(tok.Token, "127.0.0.1:443", "not-an-ip")); code != http.StatusForbidden {
		t.Fatalf("garbage header allowed a loopback peer through: %d", code)
	}
}

func TestTokenNetworks_EmptyMeansAnyAndUpdateRoute(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"ci","abilities":["read"]}`)
	if code, _ := serveTokenNet(rt, tokenNetReq(tok.Token, "192.0.2.1:4000", "")); code != http.StatusOK {
		t.Fatalf("unrestricted token refused: %d", code)
	}
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/auth/tokens/"+tok.ID+"/networks", body))
		return rec
	}
	if rec := put(`{"allowed_networks":["10.0.0.0/8"]}`); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if code, _ := serveTokenNet(rt, tokenNetReq(tok.Token, "192.0.2.1:4000", "")); code != http.StatusForbidden {
		t.Fatalf("restricted token allowed from outside: %d", code)
	}
	if rec := put(`{"allowed_networks":["nonsense"]}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeInvalidNetworks) {
		t.Fatalf("bad entry: %d %s", rec.Code, rec.Body)
	}
	if rec := put(`{"allowed_networks":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("clear: %d", rec.Code)
	}
	if code, _ := serveTokenNet(rt, tokenNetReq(tok.Token, "192.0.2.1:4000", "")); code != http.StatusOK {
		t.Fatalf("cleared token refused: %d", code)
	}
}

func TestTokenNetworks_UpdateNeedsSessionAndOwnership(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"ci","abilities":["root"]}`)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/auth/tokens/"+tok.ID+"/networks", strings.NewReader(`{"allowed_networks":[]}`))
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("a token lifted its own network limit: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/auth/tokens/tok_missing/networks", `{"allowed_networks":[]}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", rec.Code)
	}
}

func TestTokenNetworks_RotationKeepsLimit(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"ci","abilities":["read"],"allowed_networks":["203.0.113.0/24"]}`)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/tokens/"+tok.ID+"/rotate", ""))
	if rec.Code != http.StatusCreated {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body)
	}
	var fresh createTokenResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &fresh)
	if code, got := serveTokenNet(rt, tokenNetReq(fresh.Token, "192.0.2.1:4000", "")); code != http.StatusForbidden || got != errCodeTokenIPNotAllowed {
		t.Fatalf("replacement dropped the limit: %d %q", code, got)
	}
}

func TestTokenNetworks_LokiBasicPasswordIsChecked(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"grafana","abilities":["read"],"allowed_networks":["203.0.113.0/24"]}`)
	req := httptest.NewRequest(http.MethodGet, "/loki/api/v1/labels", nil)
	req.SetBasicAuth("grafana", tok.Token)
	req.RemoteAddr = "192.0.2.1:4000"
	if code, got := serveTokenNet(rt, req); code != http.StatusForbidden || got != errCodeTokenIPNotAllowed {
		t.Fatalf("basic auth skipped the network check: %d %q", code, got)
	}
}

func TestTokenNetworks_LimitedTokenCannotMintSessionLink(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"root","abilities":["root"],"allowed_networks":["127.0.0.0/8"]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session-links", nil)
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	req.RemoteAddr = "127.0.0.1:1"
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("limited token minted a session link: %d %s", rec.Code, rec.Body)
	}
}

type brokenNetworks struct{ *store.DB }

func (brokenNetworks) GetAPITokenNetworks(context.Context, string) ([]string, error) {
	return nil, errors.New("read failed")
}

func TestTokenNetworks_StoreErrorFailsClosedUnknownTokenPassesThrough(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, cookie, `{"name":"ci","abilities":["read"]}`)
	rt.tokens = brokenNetworks{db}
	if code, got := serveTokenNet(rt, tokenNetReq(tok.Token, "192.0.2.1:4000", "")); code != http.StatusServiceUnavailable || got != errCodeTokenNetworksUnavailable {
		t.Fatalf("store error: %d %q", code, got)
	}
	if code, _ := serveTokenNet(rt, tokenNetReq("no-such-token", "192.0.2.1:4000", "")); code != http.StatusUnauthorized {
		t.Fatalf("unknown token: %d", code)
	}
}
