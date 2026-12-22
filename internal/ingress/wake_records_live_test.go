package ingress

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestWakeHoldAndReplayRecordOncePerCall boots the real chain: one held 307
// and its replay must each leave one edge record, both showing the client's own request.
func TestWakeHoldAndReplayRecordOncePerCall(t *testing.T) {
	skipUnderLoad(t)
	SetWakePairLimits(time.Minute, 16)
	t.Cleanup(resetWakePairLimits)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "ok") }))
	defer app.Close()
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(WakeHeldHeader, "1")
		http.Redirect(w, r, "http://fn.test/x", http.StatusTemporaryRedirect)
	}))
	defer hook.Close()

	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "wakerec", ListenAddr: addr, RequestStats: true,
		HostApps:   map[string]string{"fn.test": "fn"},
		Routes:     []ProxyRoute{{Hosts: []string{"fn.test"}, Stable: "fn"}},
		WakeRoutes: []WakeRoute{{Hosts: []string{"fn.test"}, Dial: hook.Listener.Addr().String(), Token: "t", App: "fn", Stable: true}},
		HTTPPort:   freePort(t), StorageDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Apps.HTTP.Servers["wakerec"].AutomaticHTTPS = &AutoHTTPSConfig{Disabled: true}
	d := New(testLogger(t))
	if err := d.Apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop(context.Background()) })
	DefaultRequestStats().SetHostOwners(map[string]string{"fn.test": "fn"})
	t.Cleanup(func() { DefaultRequestStats().SetHostOwners(map[string]string{}) })
	DefaultAccessLog().Purge("fn.test")

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func() int {
		req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/x", nil)
		req.Host = "fn.test"
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	PublishStableBackends(map[string]StableState{"fn": {Asleep: true}})
	t.Cleanup(func() { PublishStableBackends(nil) })
	if c := do(); c != http.StatusTemporaryRedirect {
		t.Fatalf("held call = %d", c)
	}
	PublishStableBackends(map[string]StableState{"fn": {Dial: app.Listener.Addr().String()}})
	if c := do(); c != http.StatusOK {
		t.Fatalf("replay = %d", c)
	}
	recs := DefaultAccessLog().Query(DefaultRequestStats().KeysForApp("fn"), AccessFilter{})
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2: %+v", len(recs), recs)
	}
	for _, rec := range recs {
		if rec.Method != http.MethodPost || rec.Path != "/x" {
			t.Errorf("record %d = %s %s, want POST /x", rec.Status, rec.Method, rec.Path)
		}
	}
	if recs[0].RequestID != recs[1].RequestID {
		t.Errorf("held call and replay ids differ: %q, %q", recs[0].RequestID, recs[1].RequestID)
	}
}
