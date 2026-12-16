package core

import (
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestSSHGuardDecider(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	times := func(n int, ago time.Duration) []time.Time {
		out := make([]time.Time, n)
		for i := range out {
			out[i] = now.Add(-ago)
		}
		return out
	}
	a := netip.MustParseAddr
	base := SSHGuardFacts{Now: now, Window: 10 * time.Minute, MaxFailures: 5, MaxBlocks: 10,
		Allow: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}}
	f := base
	f.Failures = map[netip.Addr][]time.Time{
		a("198.51.100.1"): times(5, time.Minute),
		a("198.51.100.2"): times(4, time.Minute),
		a("198.51.100.3"): times(9, time.Hour),
		a("203.0.113.9"):  times(9, time.Minute),
		a("10.0.0.4"):     times(9, time.Minute),
		a("127.0.0.1"):    times(9, time.Minute),
		a("fe80::1"):      times(9, time.Minute),
		a("100.100.0.1"):  times(9, time.Minute),
		a("2001:db8::7"):  times(6, time.Minute),
	}
	got := JudgeSSHGuard(f).Block
	want := []netip.Addr{a("2001:db8::7"), a("198.51.100.1")}
	if !slices.Equal(got, want) {
		t.Fatalf("block = %v, want %v", got, want)
	}
	f.MaxBlocks, f.Blocked = 2, []netip.Addr{a("192.0.2.1"), a("203.0.113.5")}
	v := JudgeSSHGuard(f)
	if len(v.Block) != 1 || !slices.Equal(v.Release, []netip.Addr{a("203.0.113.5")}) {
		t.Fatalf("cap or release wrong: %+v", v)
	}
	f.Ignore = map[netip.Addr]time.Time{a("2001:db8::7"): now}
	if got := JudgeSSHGuard(f).Block; !slices.Equal(got, []netip.Addr{a("198.51.100.1")}) {
		t.Fatalf("ignored failures counted: %v", got)
	}
}
