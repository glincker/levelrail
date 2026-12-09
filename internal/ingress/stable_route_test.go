package ingress

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func stableOpts(dial string) RoutesOptions {
	return RoutesOptions{
		ServerName: "ingress", ListenAddr: ":8443",
		Routes:     []ProxyRoute{{Hosts: []string{"app.example.com"}, BackendDial: dial, Stable: "web"}},
		WakeRoutes: []WakeRoute{{Hosts: []string{"app.example.com"}, Dial: "127.0.0.1:9", Token: "t", App: "web", Stable: true}},
	}
}

func TestStableRouteConfigSameAsleepAndAwake(t *testing.T) {
	asleep, err := BuildRoutesConfig(stableOpts(""))
	if err != nil {
		t.Fatalf("asleep: %v", err)
	}
	awake, err := BuildRoutesConfig(stableOpts("10.0.0.2:3000"))
	if err != nil {
		t.Fatalf("awake: %v", err)
	}
	a, _ := json.Marshal(asleep)
	b, _ := json.Marshal(awake)
	if !bytes.Equal(a, b) {
		t.Fatal("stable route config changed between sleep and wake, which would reload the ingress")
	}
	if !bytes.Contains(a, []byte(stableSwitchHandlerName)) || bytes.Contains(a, []byte("10.0.0.2")) {
		t.Fatal("stable route must be a switch with no dial in the config")
	}
}

func TestStableRouteUnpairedHostIsDropped(t *testing.T) {
	opts := stableOpts("10.0.0.2:3000")
	opts.WakeRoutes = nil
	cfg, err := BuildRoutesConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cfg)
	if bytes.Contains(b, []byte(stableSwitchHandlerName)) {
		t.Fatal("a host without its wake chain must stay unrouted")
	}
}

func TestStableBackendFailsClosed(t *testing.T) {
	PublishStableBackends(map[string]StableState{"asleep": {Asleep: true, Dial: "x:1"}, "empty": {}, "up": {Dial: "10.0.0.2:3000"}})
	t.Cleanup(func() { PublishStableBackends(nil) })
	for _, app := range []string{"missing", "asleep", "empty"} {
		if _, ok := StableBackend(app); ok {
			t.Fatalf("%s must take the wake chain", app)
		}
	}
	if d, ok := StableBackend("up"); !ok || d != "10.0.0.2:3000" {
		t.Fatalf("up: got %q %v", d, ok)
	}
	src := &appUpstreamsModule{App: "asleep"}
	if _, err := src.GetUpstreams(httptest.NewRequest("GET", "/", nil)); err == nil {
		t.Fatal("upstream source must error with no live backend")
	}
	MergeStableBackends(map[string]StableState{"asleep": {Dial: "10.0.0.3:3000"}})
	if _, ok := StableBackend("up"); !ok {
		t.Fatal("merge must keep entries it does not name")
	}
}
