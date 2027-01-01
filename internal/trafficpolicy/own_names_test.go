package trafficpolicy

import (
	"context"
	"net/netip"
	"slices"
	"testing"
	"time"
)

func useOwnNames(t *testing.T, r Resolver) *nameCache {
	t.Helper()
	old := ownNames
	ownNames = &nameCache{resolver: r}
	t.Cleanup(func() { ownNames = old })
	return ownNames
}

// A server configured by name is still this server.
func TestEgressGuardResolvesOwnNames(t *testing.T) {
	useOwnNames(t, fakeResolver{"panel.example.org": {netip.MustParseAddr("::ffff:198.51.100.7")}})
	g := EgressGuardFromEnv(func(string) string { return "" }, "panel.example.org")
	if err := g.Check(netip.MustParseAddr("198.51.100.7")); err == nil {
		t.Fatal("the address behind the configured name is allowed")
	}
	if err := g.Check(netip.MustParseAddr("198.51.100.8")); err != nil {
		t.Fatalf("neighbour refused: %v", err)
	}
}

func TestOwnNamesKeepLastGoodAnswer(t *testing.T) {
	first, second := netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("198.51.100.9")
	dns := fakeResolver{"panel.example.org": {first}}
	c := useOwnNames(t, dns)
	now := time.Now()
	for _, step := range []struct {
		name   string
		answer []netip.Addr
		after  time.Duration
		want   netip.Addr
	}{
		{"first answer", []netip.Addr{first}, 0, first},
		{"cached inside the minute", []netip.Addr{second}, ownNameTTL / 2, first},
		{"lookup fails later", nil, 2 * ownNameTTL, first},
		{"new answer replaces it", []netip.Addr{second}, 4 * ownNameTTL, second},
	} {
		delete(dns, "panel.example.org")
		if step.answer != nil {
			dns["panel.example.org"] = step.answer
		}
		if got := c.addrs([]string{"panel.example.org"}, now.Add(step.after)); !slices.Equal(got, []netip.Addr{step.want}) {
			t.Fatalf("%s: got %v, want %s", step.name, got, step.want)
		}
	}
}

func TestOwnNamesRetryUnresolvedNameSoon(t *testing.T) {
	want := netip.MustParseAddr("198.51.100.7")
	dns := fakeResolver{}
	c := useOwnNames(t, dns)
	names, now := []string{"panel.example.org"}, time.Now()
	if got := c.addrs(names, now); len(got) != 0 {
		t.Fatalf("unresolvable name gave %v", got)
	}
	dns["panel.example.org"] = []netip.Addr{want}
	if got := c.addrs(names, now.Add(5*time.Second)); !slices.Equal(got, []netip.Addr{want}) {
		t.Fatalf("5s after a failed first lookup: got %v, want %s", got, want)
	}
}

// stuckResolver never answers slow.example.org until release is closed.
type stuckResolver struct {
	fakeResolver
	started, release chan struct{}
}

func (r stuckResolver) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	if host == "slow.example.org" {
		close(r.started)
		<-r.release
	}
	return r.fakeResolver.LookupNetIP(ctx, network, host)
}

func TestOwnNamesSlowLookupDoesNotBlockOthers(t *testing.T) {
	want := netip.MustParseAddr("198.51.100.7")
	r := stuckResolver{fakeResolver{"panel.example.org": {want}}, make(chan struct{}), make(chan struct{})}
	c := useOwnNames(t, r)
	slow := make(chan struct{})
	go func() {
		defer close(slow)
		c.addrs([]string{"slow.example.org"}, time.Now())
	}()
	<-r.started
	got := make(chan []netip.Addr, 1)
	go func() { got <- c.addrs([]string{"panel.example.org"}, time.Now()) }()
	select {
	case a := <-got:
		if !slices.Equal(a, []netip.Addr{want}) {
			t.Errorf("got %v, want %s", a, want)
		}
	case <-time.After(5 * time.Second):
		t.Error("another name waited for the stuck lookup")
	}
	close(r.release)
	<-slow
}
