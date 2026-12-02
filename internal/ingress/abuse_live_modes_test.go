package ingress

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/abuse"
)

// TestAbuseDefense_LiveReplayAndFailOpen drives real requests through the
// embedded Caddy: replay (log only) never blocks but counts would-blocks,
// and an unreadable policy serves traffic and moves the fail-open counter.
func TestAbuseDefense_LiveReplayAndFailOpen(t *testing.T) {
	skipUnderLoad(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "app")
	}))
	defer upstream.Close()
	dial := upstream.Listener.Addr().String()

	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	h := DefaultHardening()
	h.TrustedProxies = []string{"127.0.0.1/32"}
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "abusemodes",
		ListenAddr: addr,
		Routes: []ProxyRoute{
			{Hosts: []string{"replay.test"}, BackendDial: dial, Abuse: &AbusePolicy{App: "abuse-live-replay", Policy: abuse.Policy{Mode: abuse.ModeLogOnly, RPS: 1, Burst: 1}}},
			{Hosts: []string{"bad.test"}, BackendDial: dial, Abuse: &AbusePolicy{App: "abuse-live-bad", Policy: abuse.Policy{Mode: abuse.ModeEnforce, DenyCIDRs: []string{"nonsense"}}}},
		},
		HTTPPort:   freePort(t),
		StorageDir: t.TempDir(),
		Hardening:  &h,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Apps.HTTP.Servers["abusemodes"].AutomaticHTTPS = &AutoHTTPSConfig{Disabled: true}
	d := New(testLogger(t))
	if err := d.Apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop(context.Background()) })

	get := func(host string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/", nil)
		req.Host = host
		req.Header.Set("X-Forwarded-For", "198.51.100.9")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	const n = 8
	for i := 0; i < n; i++ {
		if code := get("replay.test"); code != http.StatusOK {
			t.Fatalf("replay request %d = %d, want 200", i, code)
		}
		if code := get("bad.test"); code != http.StatusOK {
			t.Fatalf("unreadable policy request %d = %d, want 200", i, code)
		}
	}
	snaps := abuse.DefaultRegistry().DrainAll()
	replay, bad := snaps["abuse-live-replay"], snaps["abuse-live-bad"]
	if replay.WouldBlock[abuse.ReasonRateLimit] < 1 {
		t.Fatalf("replay counted no would-block: %+v", replay)
	}
	for _, c := range replay.Blocked {
		if c != 0 {
			t.Fatalf("replay counted a real block: %+v", replay)
		}
	}
	if bad.FailOpen < 1 {
		t.Fatalf("fail-open counter did not move: %+v", bad)
	}
}
