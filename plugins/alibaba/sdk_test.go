package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

func mustCreds(t *testing.T, raw []byte) creds {
	t.Helper()
	c, err := parseCreds(raw)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSDKSendsV3HeadersAndUserAgent(t *testing.T) {
	f, c := setup(t)
	if _, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: good()}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("no call reached the fake")
	}
	h := f.calls[len(f.calls)-1].hdr
	for _, name := range []string{"x-acs-action", "x-acs-version", "x-acs-date", "x-acs-signature-nonce", "x-acs-content-sha256"} {
		if h.Get(name) == "" {
			t.Fatalf("missing header %s", name)
		}
	}
	if !strings.HasPrefix(h.Get("Authorization"), algorithm+" Credential="+goodID+",") {
		t.Fatalf("authorization %q", h.Get("Authorization"))
	}
	if !strings.Contains(h.Get("User-Agent"), userAgent) {
		t.Fatalf("user agent %q lacks %s", h.Get("User-Agent"), userAgent)
	}
}

func TestSDKDoesNotRetryOnItsOwn(t *testing.T) {
	var n atomic.Int32
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"Code":"InternalError","Message":"boom"}`))
	}))
	t.Cleanup(hs.Close)
	cl := newClient(hs.URL)
	r, err := cl.call(context.Background(), mustCreds(t, good()), "ap-southeast-1", "RunInstances", url.Values{"ImageId": {"x"}}, false)
	if err != nil || r.code != 500 {
		t.Fatalf("code %d err %v", r.code, err)
	}
	if n.Load() != 1 {
		t.Fatalf("create made %d calls, want exactly 1", n.Load())
	}
	// A throttled write is also never repeated, a throttled read is (up to readRetries).
	n.Store(0)
	thr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"Code":"Throttling.User","Message":"slow"}`))
	}))
	t.Cleanup(thr.Close)
	cl = newClient(thr.URL)
	cl.sleep = func(context.Context, time.Duration) error { return nil }
	if _, err := cl.call(context.Background(), mustCreds(t, good()), "ap-southeast-1", "DeleteInstance", nil, false); err != nil || n.Load() != 1 {
		t.Fatalf("delete made %d calls err %v", n.Load(), err)
	}
}

func TestNoDefaultCredentialChain(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".aliyun"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := `{"current":"default","profiles":[{"name":"default","mode":"AK","access_key_id":"` + goodID + `","access_key_secret":"` + goodSecret + `"}]}`
	if err := os.WriteFile(filepath.Join(home, ".aliyun", "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", goodID)
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", goodSecret)
	t.Setenv("ALIBABA_CLOUD_PROFILE", "default")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_FILE", filepath.Join(home, ".aliyun", "config.json"))
	t.Setenv("ALIBABA_CLOUD_ECS_METADATA", "role")
	f, c := setup(t)
	// A rejected key stays rejected: neither the env keys nor the config file may rescue it.
	_, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: credJSON(badID, badSecret)})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("want Unauthenticated, got %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, call := range f.calls {
		if strings.Contains(call.raw, goodID) {
			t.Fatalf("a default chain key reached the wire: %s", call.raw)
		}
	}
}

type hostRecorder struct{ hosts []string }

func (h *hostRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	h.hosts = append(h.hosts, r.URL.Host)
	rec := httptest.NewRecorder()
	_, _ = rec.WriteString(`{}`)
	return rec.Result(), nil
}

func TestEgressHostsAreExactlyPluginYAML(t *testing.T) {
	raw, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	in := false
	for _, l := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(l, "outbound_hosts:"):
			in = true
		case in && strings.HasPrefix(l, "  - "):
			allowed[strings.TrimSpace(strings.TrimPrefix(l, "  - "))] = true
		default:
			in = false
		}
	}
	// A suffix override in the environment must not move the host.
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "evil.example")
	rec := &hostRecorder{}
	cl := newClient("")
	cl.httpc = &http.Client{Transport: rec}
	c := mustCreds(t, good())
	used := map[string]bool{}
	for _, r := range regions {
		before := len(rec.hosts)
		if _, err := cl.call(context.Background(), c, r.id, "DescribeRegions", nil, false); err != nil {
			t.Fatal(err)
		}
		used[rec.hosts[before]] = true
		if _, err := cl.vpcCall(context.Background(), c, r.id, "DescribeVpcs", nil, false); err != nil {
			t.Fatal(err)
		}
		used[rec.hosts[before+1]] = true
	}
	if _, err := cl.stsCall(context.Background(), c, "GetCallerIdentity"); err != nil {
		t.Fatal(err)
	}
	used[rec.hosts[len(rec.hosts)-1]] = true
	if _, err := bssSend(context.Background(), &service{cl: cl}, c, "", url.Values{}); err != nil {
		t.Fatal(err)
	}
	used[rec.hosts[len(rec.hosts)-1]] = true
	for h := range used {
		if !allowed[h] {
			t.Fatalf("host %s is not in plugin.yaml", h)
		}
	}
	for h := range allowed {
		if !used[h] {
			t.Fatalf("plugin.yaml lists %s but no call reaches it", h)
		}
	}
}

func TestPinnedClientRefusesOtherHosts(t *testing.T) {
	p := &pinned{ctx: context.Background(), host: "ecs.ap-southeast-1.aliyuncs.com", httpc: &http.Client{Transport: &hostRecorder{}}}
	req, _ := http.NewRequest(http.MethodPost, "https://example.com/", nil)
	if _, err := p.Call(req, nil); err == nil {
		t.Fatal("a foreign host was allowed")
	}
}

func TestSDKErrorTextIsRedacted(t *testing.T) {
	secret := "sEcReT/+value==" //nolint:gosec // fake value for the redaction test
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		msg := "RequestId R-77 bad " + secret + " " + url.QueryEscape(secret) + " " + base64.StdEncoding.EncodeToString([]byte(secret)) + " " + goodID
		_ = json.NewEncoder(w).Encode(map[string]string{"Code": "InvalidParameter", "Message": msg, "RequestId": "R-77"})
	}))
	t.Cleanup(hs.Close)
	c := mustCreds(t, credJSON(goodID, secret))
	var out map[string]any
	err := newClient(hs.URL).get(context.Background(), c, "ap-southeast-1", "DescribeRegions", nil, &out)
	if err == nil {
		t.Fatal("want an error")
	}
	for _, bad := range []string{secret, url.QueryEscape(secret), base64.StdEncoding.EncodeToString([]byte(secret)), goodID} {
		if strings.Contains(err.Error(), bad) {
			t.Fatalf("error leaks %q: %v", bad, err)
		}
	}
}
