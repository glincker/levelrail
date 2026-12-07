package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/provision/hostingerfake"
)

func hostingerAccountRouter(t *testing.T, base string) (*Router, *http.Cookie, *fakeNodeProviderSecrets) {
	t.Helper()
	secrets := newFakeNodeProviderSecrets()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(secrets),
		Option(func(rt *Router) { rt.hostingerTestBase = base }))
	return rt, loginTestSession(t, rt, db), secrets
}

func TestCloudAccounts_HostingerConnectVerifyAndTokenStaysSealed(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	rt, cookie, secrets := hostingerAccountRouter(t, fake.URL)

	body := `{"provider":"hostinger","method":"api_token","token":"` + fake.Token + `","label":"main","verify":true,"id":"hostinger-main"}`
	code, resp := teamDo(t, rt, http.MethodPost, "/api/v1/cloud-accounts", body, withCookie(cookie))
	if code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, resp)
	}
	if strings.Contains(resp, fake.Token) {
		t.Error("create response echoed the token")
	}
	if len(secrets.values) != 1 {
		t.Fatalf("sealed values = %v", secrets.values)
	}
	for _, v := range secrets.values {
		if v != fake.Token {
			t.Error("sealed value is not the submitted token")
		}
	}
	code, resp = teamDo(t, rt, http.MethodGet, "/api/v1/cloud-accounts/hostinger-main", "", withCookie(cookie))
	if code != http.StatusOK || strings.Contains(resp, fake.Token) {
		t.Fatalf("get = %d %s", code, resp)
	}
	code, resp = teamDo(t, rt, http.MethodPost, "/api/v1/cloud-accounts/hostinger-main/verify", "{}", withCookie(cookie))
	var res cloudCheckResult
	if code != http.StatusOK || json.Unmarshal([]byte(resp), &res) != nil || !res.OK {
		t.Fatalf("verify = %d %s", code, resp)
	}
	if strings.Contains(resp, fake.Token) {
		t.Error("verify echoed the token")
	}
}

func TestCloudAccounts_HostingerBadTokenIsRefusedWithoutEchoingIt(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	rt, cookie, secrets := hostingerAccountRouter(t, fake.URL)
	body := `{"provider":"hostinger","method":"api_token","token":"tok-wrong","verify":true}`
	code, resp := teamDo(t, rt, http.MethodPost, "/api/v1/cloud-accounts", body, withCookie(cookie))
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("create with bad token = %d %s", code, resp)
	}
	if strings.Contains(resp, "tok-wrong") || len(secrets.values) != 0 {
		t.Errorf("bad token leaked or stored: %s %v", resp, secrets.values)
	}
}
