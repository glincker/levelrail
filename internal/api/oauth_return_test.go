package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestOAuthReturnPathValidation(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/deploy?repo=x", "/deploy?repo=x"},
		{"//evil", ""},
		{`/\evil`, ""},
		{"https://x", ""},
		{"javascript:alert(1)", ""},
		{"/\tevil", ""},
		{"/login?redirect=/x", ""},
		{"/" + strings.Repeat("a", oauthMaxReturnLen), ""},
		{"", ""},
	}
	for _, tc := range tests {
		r := httptest.NewRequest(http.MethodGet, "/start?"+url.Values{"return": {tc.in}}.Encode(), nil)
		if got := returnPathParam(r); got != tc.want {
			t.Errorf("returnPathParam(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestOAuthReturnPathSurvivesProviderRoundTrip(t *testing.T) {
	tests := []struct{ name, back, want string }{
		{"deep link", "/deploy?repo=x", "/oauth/complete?to=%2Fdeploy%3Frepo%3Dx"},
		{"foreign origin is dropped", "//evil.example", "/oauth/complete"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newOAuthHarness(t, modeLibrary)
			h.enable(store.OAuthProviderOIDC, "")
			rec := h.get(h.startPath(store.OAuthProviderOIDC)+"?"+url.Values{"return": {tc.back}}.Encode(), true)
			authorize, err := url.Parse(rec.Header().Get("Location"))
			if err != nil || authorize.Query().Get("state") == "" {
				t.Fatalf("start location = %q, %v", rec.Header().Get("Location"), err)
			}
			if strings.Contains(authorize.RawQuery, "evil") || strings.Contains(authorize.RawQuery, "deploy") {
				t.Fatalf("destination reached the provider: %s", authorize.RawQuery)
			}
			code := h.idp.grant(t, authorize.String(), fakeIdentity{Sub: "s-return", Email: "back@example.test", Verified: true})
			done := h.get(h.callbackPath(store.OAuthProviderOIDC)+"?state="+url.QueryEscape(authorize.Query().Get("state"))+"&code="+code, true)
			if got := done.Header().Get("Location"); got != tc.want {
				t.Fatalf("callback location = %q, want %q", got, tc.want)
			}
		})
	}
}
