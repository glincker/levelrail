package ingress

import (
	"testing"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestForwardHandleAppStates(t *testing.T) {
	rule := trafficpolicy.Forwarder{
		Match:       trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: "/fn"},
		Action:      trafficpolicy.ActionApp,
		App:         "hello",
		StripPrefix: true,
	}
	wake := WakeRoute{Dial: "127.0.0.1:1", Token: "t", App: "hello"}
	tests := []struct {
		name       string
		policy     RoutePolicy
		wantLen    int
		wantWakeRW bool
	}{
		{"running proxies with strip", RoutePolicy{AppDials: map[string]string{"hello": "127.0.0.1:9"}}, 2, false},
		{"asleep wakes the app", RoutePolicy{AppWake: map[string]WakeRoute{"hello": wake}}, 4, true},
		{"running wins over a stale wake entry", RoutePolicy{AppDials: map[string]string{"hello": "127.0.0.1:9"}, AppWake: map[string]WakeRoute{"hello": wake}}, 2, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.policy.forwardHandle(rule, 0)
			if len(got) != tc.wantLen {
				t.Fatalf("handlers = %d, want %d", len(got), tc.wantLen)
			}
			isWake := false
			for _, h := range got {
				if r, ok := h.(RewriteHandler); ok && r.URI == WakePath {
					isWake = true
				}
			}
			if isWake != tc.wantWakeRW {
				t.Fatalf("wake rewrite = %v, want %v in %T", isWake, tc.wantWakeRW, got)
			}
		})
	}
}
