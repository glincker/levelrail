package ingress

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func TestWakeChainsStartWithRequestStats(t *testing.T) {
	plain := RoutesOptions{
		ServerName: "ingress", ListenAddr: ":8443",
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

	stable, err := BuildRoutesConfig(stableOpts(""))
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

func TestWakePairExpires(t *testing.T) {
	p := &wakePairs{m: map[string]wakePair{}}
	r := httptest.NewRequest(http.MethodGet, "http://x.example.com/a", nil)
	r.RemoteAddr = "203.0.113.1:1"
	now := time.Now()
	p.put(r, "id1", now)
	if _, ok := p.take(r, now.Add(24*time.Hour)); ok {
		t.Fatal("expired pairing must not match")
	}
}
