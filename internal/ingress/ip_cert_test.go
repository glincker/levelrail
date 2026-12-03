package ingress

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
)

func ipRoutesOptions() RoutesOptions {
	return RoutesOptions{
		ServerName: "s", ListenAddr: ":443", TLS: true, ACMEEnabled: true, ACMEEmail: "ops@levelrail.dev",
		FallbackCertLifetime: "6h",
		Routes: []ProxyRoute{
			{Hosts: []string{"app.levelrail.dev"}, BackendDial: "127.0.0.1:1"},
			{Hosts: []string{"203.0.113.7", "192.168.1.5"}, BackendDial: "127.0.0.1:2"},
		},
	}
}

func TestIPCertPolicyJSON(t *testing.T) {
	opts := ipRoutesOptions()
	opts.IPHosting = &IPHosting{PublicIPs: []string{"203.0.113.7"}, LANIPs: []string{"192.168.1.5"}, Profile: "shortlived"}
	cfg, err := BuildRoutesConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(cfg.Apps.TLS.Automation.Policies)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"subjects":["203.0.113.7"],"issuers":[{"module":"acme","email":"ops@levelrail.dev","profile":"shortlived"},{"module":"internal","lifetime":"6h"}]},` +
		`{"subjects":["192.168.1.5"],"issuers":[{"module":"internal"}]},` +
		`{"subjects":["app.levelrail.dev"],"issuers":[{"module":"acme","email":"ops@levelrail.dev"},{"module":"internal","lifetime":"6h"}]}]`
	if string(got) != want {
		t.Fatalf("policies\n got %s\nwant %s", got, want)
	}
	if sni := cfg.Apps.HTTP.Servers["s"].TLSConnPolicies; len(sni) != 1 || sni[0].DefaultSNI != "203.0.113.7" {
		t.Fatalf("default sni = %+v", sni)
	}
}

func TestIPCertACMEOffAndIPOnly(t *testing.T) {
	for _, acme := range []bool{true, false} {
		opts := ipRoutesOptions()
		opts.ACMEEnabled = acme
		opts.Routes = opts.Routes[1:]
		opts.IPHosting = &IPHosting{PublicIPs: []string{"203.0.113.7"}, LANIPs: []string{"192.168.1.5"}, Profile: "shortlived"}
		cfg, err := BuildRoutesConfig(opts)
		if err != nil {
			t.Fatal(err)
		}
		policies := cfg.Apps.TLS.Automation.Policies
		for _, p := range policies {
			if len(p.Subjects) == 0 {
				t.Fatalf("acme=%v: catch-all policy %+v", acme, policies)
			}
		}
		raw, _ := json.Marshal(policies)
		if !acme && strings.Contains(string(raw), `"acme"`) {
			t.Fatalf("acme off must not order publicly: %s", raw)
		}
	}
}

func TestIPCertUnroutedOrPlainHTTPChangesNothing(t *testing.T) {
	base, err := BuildRoutesConfig(ipRoutesOptions())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(base)
	for name, h := range map[string]*IPHosting{"nil": nil, "empty": {}, "unrouted": {PublicIPs: []string{"198.51.100.9"}}} {
		opts := ipRoutesOptions()
		opts.IPHosting = h
		cfg, err := BuildRoutesConfig(opts)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(cfg); string(got) != string(want) {
			t.Fatalf("%s changed the config:\n%s\n%s", name, got, want)
		}
	}
}

// A client of an IP URL sends no server name. The embedded Caddy must answer
// with a certificate for the local address, or behind NAT for the public one.
func TestIPCertServedWithoutSNI(t *testing.T) {
	skipUnderLoad(t)
	for name, tc := range map[string]struct {
		ip      string
		hosting IPHosting
	}{
		"local address":   {"127.0.0.1", IPHosting{LANIPs: []string{"127.0.0.1"}}},
		"public over nat": {"203.0.113.7", IPHosting{PublicIPs: []string{"203.0.113.7"}}},
	} {
		t.Run(name, func(t *testing.T) {
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "dashboard")
			}))
			defer backend.Close()
			port := freePort(t)
			dir := t.TempDir()
			cfg, err := BuildRoutesConfig(RoutesOptions{
				ServerName: "ip", ListenAddr: fmt.Sprintf("127.0.0.1:%d", port), TLS: true, AdminListen: "off", StorageDir: dir,
				Routes:    []ProxyRoute{{Hosts: []string{tc.ip}, BackendDial: backend.Listener.Addr().String()}},
				IPHosting: &tc.hosting,
			})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := caddy.Load(raw, true); err != nil {
				t.Fatalf("load: %v", err)
			}
			t.Cleanup(func() { _ = caddy.Stop() })

			var body string
			deadline := time.Now().Add(15 * time.Second)
			for {
				body, err = getOverInternalCA(dir, tc.ip, port)
				if err == nil || time.Now().After(deadline) {
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
			if err != nil || body != "dashboard" {
				t.Fatalf("body %q err %v", body, err)
			}
		})
	}
}

// getOverInternalCA dials loopback while verifying the certificate and Host for ip.
func getOverInternalCA(dir, ip string, port int) (string, error) {
	root, err := readFileInDir(dir, "pki/authorities/local/root.crt")
	if err != nil {
		return "", err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(root)
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: ip, MinVersion: tls.VersionTLS12},
	}}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, fmt.Sprintf("https://127.0.0.1:%d/", port), nil)
	if err != nil {
		return "", err
	}
	req.Host = ip
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func readFileInDir(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(name)
}
