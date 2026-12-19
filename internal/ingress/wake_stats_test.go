package ingress

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/probemark"
)

func TestWakeChainsStartWithRequestStats(t *testing.T) {
	plain := RoutesOptions{
		ServerName: "ingress", ListenAddr: ":8443", RequestStats: true,
		WakeRoutes: []WakeRoute{{Hosts: []string{"a.example.com"}, Dial: "127.0.0.1:9", Token: "t", App: "web"}},
	}
	cfg, err := BuildRoutesConfig(plain)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cfg)
	var c struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Routes []struct {
						Handle []map[string]any `json:"handle"`
					} `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range c.Apps.HTTP.Servers["ingress"].Routes {
		if len(r.Handle) > 0 && strings.Contains(string(raw), `"a.example.com"`) && r.Handle[0]["handler"] == "request_stats" {
			found = true
		}
	}
	if !found {
		t.Fatalf("plain wake chain must start with request_stats: %s", raw)
	}

	so := stableOpts("")
	so.RequestStats = true
	stable, err := BuildRoutesConfig(so)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(stable)
	var s struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Routes []struct {
						Handle []struct {
							Wake []struct {
								Handle []map[string]any `json:"handle"`
							} `json:"wake"`
						} `json:"handle"`
					} `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	ok := false
	for _, r := range s.Apps.HTTP.Servers["ingress"].Routes {
		for _, h := range r.Handle {
			if len(h.Wake) > 0 && len(h.Wake[0].Handle) > 0 && h.Wake[0].Handle[0]["handler"] == "request_stats" {
				ok = true
			}
		}
	}
	if !ok {
		t.Fatalf("stable wake chain must start with request_stats: %s", raw)
	}
}

// Not parallel: it uses the process-wide access log and pairing map.
func TestHeldRedirectAndReplayShareOneRequestID(t *testing.T) {
	SetWakePairLimits(time.Minute, 16)
	t.Cleanup(func() { SetWakePairLimits(0, 0) })
	mod := requestStatsModule{Key: "pair.example.com"}
	serve := func(r *http.Request, next caddyhttp.HandlerFunc) *httptest.ResponseRecorder {
		t.Helper()
		rr := httptest.NewRecorder()
		if err := mod.ServeHTTP(rr, r, next); err != nil {
			t.Fatal(err)
		}
		return rr
	}
	held := httptest.NewRequest(http.MethodGet, "http://pair.example.com/fn", nil)
	held.RemoteAddr = "203.0.113.9:4000"
	rr := serve(held, func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(WakeHeldHeader, "1")
		http.Redirect(w, r, "https://pair.example.com/fn", http.StatusTemporaryRedirect)
		return nil
	})
	if rr.Header().Get(WakeHeldHeader) != "" {
		t.Fatal("X-Wake-Held reached the client")
	}
	firstID := rr.Header().Get(headerRequestID)

	replay := httptest.NewRequest(http.MethodGet, "http://pair.example.com/fn", nil)
	replay.RemoteAddr = "203.0.113.9:4001"
	replay.Header.Set(headerRequestID, "client-chosen")
	rr = serve(replay, func(_ http.ResponseWriter, _ *http.Request) error { return nil })
	if got := rr.Header().Get(headerRequestID); got != firstID {
		t.Fatalf("replay id = %q, want %q", got, firstID)
	}

	again := httptest.NewRequest(http.MethodGet, "http://pair.example.com/fn", nil)
	again.RemoteAddr = "203.0.113.9:4002"
	rr = serve(again, func(http.ResponseWriter, *http.Request) error { return nil })
	if rr.Header().Get(headerRequestID) == firstID {
		t.Fatal("a pairing must be used once")
	}
}

// Not parallel: it reads the process-wide request stats.
func TestWakingAnswersStayOutOfStatusCounters(t *testing.T) {
	key := "waking.example.com"
	DefaultRequestStats().SetHostOwners(map[string]string{key: "waking-app"})
	t.Cleanup(func() { DefaultRequestStats().SetHostOwners(map[string]string{}) })
	mod := requestStatsModule{Key: key, Wake: true}
	r := httptest.NewRequest(http.MethodGet, "http://waking.example.com/", nil)
	r.RemoteAddr = "203.0.113.20:1"
	err := mod.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set(WakeHeldHeader, "1")
		w.WriteHeader(http.StatusServiceUnavailable)
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	win := DefaultRequestStats().DrainByApp()["waking-app"]
	if win.Waking != 1 || win.Requests != 0 || win.Status5xx != 0 || win.UpstreamErrors != 0 {
		t.Fatalf("window = %+v", win)
	}
}

func TestWakeChainStepsAsideForMarkedProbes(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "http://probe.example.com/", nil)
	r.Header.Set(probemark.Header, "nonce")
	reached := false
	err := requestStatsModule{Key: "probe.example.com", Wake: true}.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) error {
		reached = r.Header.Get(probemark.Header) == "nonce"
		return nil
	}))
	if err != nil || !reached {
		t.Fatalf("the probe mark must reach the probe handler untouched: %v %v", err, reached)
	}
}

func TestWakePairAmbiguousPairsNeither(t *testing.T) {
	SetWakePairLimits(time.Minute, 16)
	t.Cleanup(func() { SetWakePairLimits(0, 0) })
	p := &wakePairs{m: map[[sha256.Size]byte]wakePair{}}
	r := httptest.NewRequest(http.MethodGet, "http://x.example.com/a", nil)
	r.RemoteAddr = "203.0.113.2:1"
	now := time.Now()
	p.put(r, "id1", now)
	p.put(r, "id2", now)
	if _, ok := p.take(r, now); ok {
		t.Fatal("two held calls with one key must pair neither")
	}
}

func TestWakePairExpires(t *testing.T) {
	SetWakePairLimits(time.Minute, 16)
	t.Cleanup(func() { SetWakePairLimits(0, 0) })
	p := &wakePairs{m: map[[sha256.Size]byte]wakePair{}}
	r := httptest.NewRequest(http.MethodGet, "http://x.example.com/a", nil)
	r.RemoteAddr = "203.0.113.1:1"
	now := time.Now()
	p.put(r, "id1", now)
	if _, ok := p.take(r, now.Add(24*time.Hour)); ok {
		t.Fatal("expired pairing must not match")
	}
}
