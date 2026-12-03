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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
)

const testIPCA = "levelrail-ip-test"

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
	opts.IPHosting = &IPHosting{PublicIPs: []string{"203.0.113.7"}, LANIPs: []string{"192.168.1.5"}, Profile: "shortlived", CAID: testIPCA}
	cfg, err := BuildRoutesConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(cfg.Apps.TLS.Automation.Policies)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"subjects":["203.0.113.7"],"issuers":[{"module":"acme","email":"ops@levelrail.dev","profile":"shortlived"},{"module":"internal","lifetime":"6h","ca":"levelrail-ip-test"}]},` +
		`{"subjects":["192.168.1.5"],"issuers":[{"module":"internal","ca":"levelrail-ip-test"}]},` +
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
		opts.IPHosting = &IPHosting{PublicIPs: []string{"203.0.113.7"}, LANIPs: []string{"192.168.1.5"}, Profile: "shortlived", CAID: testIPCA}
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
	for name, h := range map[string]*IPHosting{"nil": nil, "empty": {}, "unrouted": {PublicIPs: []string{"198.51.100.9"}, CAID: testIPCA}, "no authority": {PublicIPs: []string{"203.0.113.7"}}} {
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

func TestIPCertLANSourceRestriction(t *testing.T) {
	opts := ipRoutesOptions()
	opts.Routes[1] = ProxyRoute{Hosts: []string{"192.168.1.5"}, BackendDial: "127.0.0.1:2", SourceRanges: []string{"192.168.0.0/16"}}
	opts.IPHosting = &IPHosting{LANIPs: []string{"192.168.1.5"}, CAID: testIPCA}
	cfg, err := BuildRoutesConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	srv := cfg.Apps.HTTP.Servers["s"]
	if len(srv.TLSConnPolicies) != 0 {
		t.Fatalf("a LAN address must not be the default server name: %+v", srv.TLSConnPolicies)
	}
	raw, err := json.Marshal(srv.Routes)
	if err != nil || !strings.Contains(string(raw), `"host":["192.168.1.5"],"remote_ip":{"ranges":["192.168.0.0/16"]}`) {
		t.Fatalf("source restriction missing: %s %v", raw, err)
	}
}

// A client of an IP URL sends no server name. The embedded Caddy must answer
// with a certificate for the local address, or behind NAT for the public one,
// and only to the allowed peers, whatever forwarded headers claim.
func TestIPCertServedWithoutSNI(t *testing.T) {
	skipUnderLoad(t)
	for name, tc := range map[string]struct {
		ip      string
		public  bool
		sources []string
		served  bool
	}{
		"local address":   {"127.0.0.1", false, []string{"127.0.0.0/8"}, true},
		"public over nat": {"203.0.113.7", true, nil, true},
		"peer not on lan": {"127.0.0.1", false, []string{"10.0.0.0/8"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "dashboard")
			}))
			defer backend.Close()
			port := freePort(t)
			dir := t.TempDir()
			id, certPEM, keyPEM, err := NewIPRootCA([]string{tc.ip}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			writeIPRoot(t, dir, id, certPEM, keyPEM)
			hosting := &IPHosting{LANIPs: []string{tc.ip}, CAID: id}
			if tc.public {
				hosting = &IPHosting{PublicIPs: []string{tc.ip}, CAID: id}
			}
			cfg, err := BuildRoutesConfig(RoutesOptions{
				ServerName: "ip", ListenAddr: fmt.Sprintf("127.0.0.1:%d", port), TLS: true, AdminListen: "off", StorageDir: dir,
				Routes:    []ProxyRoute{{Hosts: []string{tc.ip}, BackendDial: backend.Listener.Addr().String(), SourceRanges: tc.sources}},
				IPHosting: hosting,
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
			var chain []*x509.Certificate
			deadline := time.Now().Add(15 * time.Second)
			for {
				body, chain, err = getOverIPRoot(certPEM, tc.ip, port)
				if err == nil || time.Now().After(deadline) {
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
			if err != nil || (body == "dashboard") != tc.served {
				t.Fatalf("body %q err %v, served want %v", body, err, tc.served)
			}
			t.Logf("leaf subject %q issuer %q", chain[0].Subject, chain[0].Issuer)
			if !strings.Contains(chain[0].Issuer.CommonName, "Local Authority") {
				t.Fatalf("issuer %q", chain[0].Issuer.CommonName)
			}
		})
	}
}

func writeIPRoot(t *testing.T, dir, id string, certPEM, keyPEM []byte) {
	t.Helper()
	base := filepath.Join(dir, "pki", "authorities", id)
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"root.crt": certPEM, "root.key": keyPEM} {
		if err := os.WriteFile(filepath.Join(base, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// getOverIPRoot dials loopback while verifying the certificate and Host for ip,
// sending a forged forwarded address that must make no difference.
func getOverIPRoot(rootPEM []byte, ip string, port int) (string, []*x509.Certificate, error) {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(rootPEM)
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: ip, MinVersion: tls.VersionTLS12},
	}}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, fmt.Sprintf("https://127.0.0.1:%d/", port), nil)
	if err != nil {
		return "", nil, err
	}
	req.Host = ip
	req.Header.Set("X-Forwarded-For", "10.1.2.3")
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return string(b), resp.TLS.PeerCertificates, err
}
