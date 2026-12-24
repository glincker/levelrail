package tailnet

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleStatus = `{"Version":"1.106.6-1-tbd219a182","BackendState":"Running","TailscaleIPs":["100.101.102.103"],
"Self":{"DNSName":"box.tail1234.ts.net.","KeyExpiry":"2027-05-01T00:00:00Z","CapMap":{"funnel":null,"https":null}},
"CurrentTailnet":{"Name":"example.com","MagicDNSEnabled":true},"CertDomains":["box.tail1234.ts.net"],
"Peer":{"nodekey:x":{"HostName":"secret-laptop"}}}`

func TestReadHostStatusOverSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	t.Setenv(socketEnv, path)
	if _, found := ReadHost(t.Context()); found {
		t.Fatal("found a daemon with no socket")
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != localAPIHost || r.Method != http.MethodGet {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(sampleStatus))
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })

	st, found := ReadHost(t.Context())
	if !found || !st.Running() || st.DNSName != "box.tail1234.ts.net" || st.Tailnet != "example.com" ||
		!st.HTTPS || !st.FunnelAllowed || !st.MagicDNS || st.KeyExpiry == nil || st.Version != "1.106.6" {
		t.Errorf("status = %+v, found %v", st, found)
	}
}

func TestBuildServeConfigKeepsFunnelExplicit(t *testing.T) {
	c := BuildServeConfig("box.t.ts.net", []Serve{{Port: 443, Upstream: "http://a:1"}, {Port: 8443, Upstream: "http://b:2", Funnel: true}})
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"TCP":{"443":{"HTTPS":true},"8443":{"HTTPS":true}},"Web":{"box.t.ts.net:443":{"Handlers":{"/":{"Proxy":"http://a:1"}}},"box.t.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://b:2"}}}},"AllowFunnel":{"box.t.ts.net:8443":true}}`
	if string(raw) != want {
		t.Errorf("config = %s", raw)
	}
	var back ServeConfig
	if err := json.Unmarshal(raw, &back); err != nil || !back.Same(c) || back.Same(ServeConfig{}) {
		t.Error("a config read back must compare equal, and differ from an empty one")
	}
}

func TestNamesKeysAndOrigins(t *testing.T) {
	for key, want := range map[string]bool{
		"tskey-auth-kABC123-secretpart": true, "tskey-client-kABC-secretpart": true,
		"tskey-api-kABC123-secretpart": false, "tskey-auth-kABC123-x?ephemeral=true": false, "tailscale up --auth-key=tskey-auth-k": false,
	} {
		if ValidKey(key) != want {
			t.Errorf("ValidKey(%q) != %v", key, want)
		}
	}
	if !strings.Contains(LoginKey("tskey-client-kABC-secretpart"), "ephemeral=false") || LoginKey("tskey-auth-kABC123-s") != "tskey-auth-kABC123-s" {
		t.Error("only OAuth secrets get login options")
	}
	if !IsName("Box.Tail1234.ts.net.") || IsName("ts.net.example.com") {
		t.Error("IsName")
	}
	if !OnlyTailnetAddrs([]string{"100.64.0.1", "fd7a:115c:a1e0::1"}) || OnlyTailnetAddrs([]string{"100.64.0.1", "1.2.3.4"}) || OnlyTailnetAddrs(nil) {
		t.Error("OnlyTailnetAddrs")
	}
	for addr, want := range map[string]string{
		":8080": "http://host.docker.internal:8080", "0.0.0.0:80": "http://host.docker.internal:80",
		"127.0.0.1:8080": "", "localhost:8080": "", "10.0.0.5:8080": "http://10.0.0.5:8080",
	} {
		if got := DashboardOrigin(addr); got != want {
			t.Errorf("DashboardOrigin(%q) = %q, want %q", addr, got, want)
		}
	}
}
