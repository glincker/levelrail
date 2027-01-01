package ingress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// An answer cached for the standalone guard must not pass a stricter one.
func TestTargetCacheKeepsGuardsApart(t *testing.T) {
	own := netip.MustParseAddr("198.51.100.7")
	for _, tc := range []struct {
		name, url string
		strict    trafficpolicy.EgressGuard
	}{
		{"private", "http://10.0.0.5:3000", trafficpolicy.EgressGuard{}},
		{"loopback", "http://127.0.0.1:3000", trafficpolicy.EgressGuard{AllowPrivate: true}},
		{"own address", "http://198.51.100.7:3000", trafficpolicy.EgressGuard{AllowPrivate: true, Own: []netip.Addr{own}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cache targetCache
			now := time.Now()
			if _, err := cache.resolve(context.Background(), standaloneEgress, net.DefaultResolver, tc.url, now); err != nil {
				t.Fatalf("standalone guard: %v", err)
			}
			if _, err := cache.resolve(context.Background(), tc.strict, net.DefaultResolver, tc.url, now); !errors.Is(err, trafficpolicy.ErrBlockedTarget) {
				t.Fatalf("strict guard err = %v, want a refusal", err)
			}
		})
	}
}

func TestTargetKeyIgnoresAddressOrder(t *testing.T) {
	a, b := netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("198.51.100.8")
	one := newTargetKey(trafficpolicy.EgressGuard{Own: []netip.Addr{a, b}}, "http://x")
	two := newTargetKey(trafficpolicy.EgressGuard{Own: []netip.Addr{b, a, a}}, "http://x")
	if one != two {
		t.Fatal("address order changes the key, so every pass would query DNS again")
	}
}
