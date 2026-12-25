package gitprovider

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestNewGuardedClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()

	t.Run("blocks loopback by default", func(t *testing.T) {
		t.Setenv(AllowPrivateEnv, "")
		resp, err := NewGuardedClient().Get(srv.URL)
		if err == nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, netguard.ErrBlockedAddress) {
			t.Fatalf("err = %v, want ErrBlockedAddress", err)
		}
	})

	t.Run("env opt-in allows loopback", func(t *testing.T) {
		t.Setenv(AllowPrivateEnv, "true")
		resp, err := NewGuardedClient().Get(srv.URL)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		_ = resp.Body.Close()
	})
}

func TestNewGuardedClient_RedirectKeepsCredentialOnItsOrigin(t *testing.T) {
	cases := []struct {
		name, auth string
		hops       []string
		refused    bool
	}{
		{"same host", "Bearer x", []string{"https://git.example.com/a", "https://git.example.com/b"}, false},
		{"upgrade to https", "Bearer x", []string{"http://git.example.com/a", "https://git.example.com/a"}, false},
		{"downgrade to http", "Bearer x", []string{"https://git.example.com/a", "http://git.example.com/a"}, true},
		{"subdomain", "Bearer x", []string{"https://example.com/a", "https://evil.example.com/a"}, true},
		{"other port", "Bearer x", []string{"https://git.example.com/a", "https://git.example.com:8443/a"}, true},
		{"upgrade then downgrade", "Bearer x", []string{"http://git.example.com/a", "https://git.example.com/a", "http://git.example.com/a"}, true},
		{"no credential", "", []string{"https://git.example.com/a", "https://cdn.example.net/a"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var reqs []*http.Request
			for _, hop := range c.hops {
				reqs = append(reqs, httptest.NewRequest(http.MethodGet, hop, nil))
			}
			if c.auth != "" {
				reqs[0].Header.Set("Authorization", c.auth)
			}
			last := len(reqs) - 1
			err := NewGuardedClient().CheckRedirect(reqs[last], reqs[:last])
			if errors.Is(err, ErrRedirectRefused) != c.refused || (!c.refused && err != nil) {
				t.Fatalf("err = %v, want refused %v", err, c.refused)
			}
		})
	}
}

func TestNewGuardedClient_RefusesCredentialedCrossHostRedirect(t *testing.T) {
	t.Setenv(AllowPrivateEnv, "true")
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	resp, err := NewGuardedClient().Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrRedirectRefused) || reached {
		t.Fatalf("err = %v, reached = %v, want a refused redirect", err, reached)
	}
}
