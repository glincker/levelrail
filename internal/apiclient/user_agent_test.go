package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const testUserAgent = "levelrail-cli/test"

func TestClient_SendsUserAgentOnEveryRequestPath(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Get("User-Agent"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-token", WithUserAgent(testUserAgent))
	ctx := context.Background()
	calls := []struct {
		name string
		do   func() error
	}{
		{"do", func() error { _, err := client.ListNodes(ctx); return err }},
		{"DeployCompose", func() error { _, err := client.DeployCompose(ctx, "web", []byte("services: {}")); return err }},
		{"DeployComposeFromTemplate", func() error {
			_, err := client.DeployComposeFromTemplate(ctx, "web", []byte("services: {}"), "tpl")
			return err
		}},
		{"postYAML", func() error {
			_, err := client.DeployComposeStack(ctx, "web", []byte("services: {}"), nil)
			return err
		}},
	}
	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			mu.Lock()
			got = nil
			mu.Unlock()
			_ = c.do()
			mu.Lock()
			defer mu.Unlock()
			if len(got) == 0 {
				t.Fatal("no request reached the server")
			}
			for _, ua := range got {
				if ua != testUserAgent {
					t.Errorf("User-Agent = %q, want %q", ua, testUserAgent)
				}
			}
		})
	}
}

func TestUserAgentTransport(t *testing.T) {
	tests := []struct {
		name string
		set  string
		want string
	}{
		{"fills a missing agent", "", testUserAgent},
		{"keeps an explicit agent", "custom/1", "custom/1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.Header.Get("User-Agent")
			}))
			defer srv.Close()

			req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.set != "" {
				req.Header.Set("User-Agent", tt.set)
			}
			resp, err := (&http.Client{Transport: UserAgentTransport(nil, testUserAgent)}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if got != tt.want {
				t.Errorf("User-Agent = %q, want %q", got, tt.want)
			}
			if tt.set == "" && req.Header.Get("User-Agent") != "" {
				t.Error("the caller's request was mutated")
			}
		})
	}
}

func TestUserAgentTransport_EmptyAgentReturnsBase(t *testing.T) {
	base := http.DefaultTransport
	if UserAgentTransport(base, "") != base {
		t.Error("an empty agent should leave the transport untouched")
	}
}

func TestPinnedToken_IdentityProbeSendsUserAgent(t *testing.T) {
	ResetServerPins()
	var probeAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == instancePath {
			probeAgent = r.Header.Get("User-Agent")
			_, _ = w.Write([]byte(serverAInfo))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	registerTokenPin("tok-a", tokenPin{
		pin:     ServerPin{InstanceID: "inst_AAAAAAAAAAAAAAAA", Fingerprint: "aaaa-bbbb"},
		enforce: true, prog: "cli", profile: "default",
	})
	client := NewClient(srv.URL, "tok-a", WithUserAgent(testUserAgent))
	if err := client.do(context.Background(), http.MethodGet, "/api/v1/apps", nil, nil); err != nil {
		t.Fatalf("pinned call: %v", err)
	}
	if probeAgent != testUserAgent {
		t.Errorf("identity probe User-Agent = %q, want %q", probeAgent, testUserAgent)
	}
}

func TestCLIUserAgent_StablePrefixNeverEmpty(t *testing.T) {
	for _, v := range []string{"", " ", "1.8.2", "dev"} {
		ua := CLIUserAgent(v)
		if !strings.HasPrefix(ua, "levelrail-cli/") || strings.HasPrefix(ua, "levelrail-cli/ ") {
			t.Errorf("CLIUserAgent(%q) = %q, want the levelrail-cli/<version> prefix", v, ua)
		}
		if !strings.Contains(ua, "("+runtime.GOOS+"/"+runtime.GOARCH+")") {
			t.Errorf("CLIUserAgent(%q) = %q, want the platform comment", v, ua)
		}
	}
}

func TestFirewallBlock_PlainDenyIsFirewallJSONIsNot(t *testing.T) {
	cases := []struct {
		name, ctype, body string
		want              bool
	}{
		{"ingress firewall deny", "text/plain; charset=utf-8", "Access denied.\n", true},
		{"token ability refusal", "application/json", `{"error":"token lacks the required ability"}`, false},
		{"json with the same words", "application/json", `{"error":"Access denied."}`, false},
		{"other plain text", "text/plain", "forbidden", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", c.ctype)
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			_, err := NewClient(srv.URL, "test-token", WithUserAgent(testUserAgent)).ListNodes(context.Background())
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
				t.Fatalf("err = %v, want a 403 APIError", err)
			}
			if got := apiErr.Firewall != nil; got != c.want {
				t.Fatalf("firewall block = %v, want %v", got, c.want)
			}
			if c.want {
				if apiErr.Firewall.UserAgent != testUserAgent {
					t.Errorf("UserAgent = %q, want %q", apiErr.Firewall.UserAgent, testUserAgent)
				}
				why, next := apiErr.Firewall.Explain("lrail")
				if !strings.Contains(why, "ingress firewall") || !strings.Contains(why, testUserAgent) || len(next) == 0 {
					t.Errorf("Explain = %q %v, want the firewall cause, the User-Agent and next steps", why, next)
				}
			}
		})
	}
}
