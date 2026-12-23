package ingress

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDNS01AllHostsFollowsLiveSwitch(t *testing.T) {
	on := false
	c := New(nil, nil, nil, WithDNS01AllHosts(func(context.Context) bool { return on }))
	if c.dns01AllHostsOn(context.Background()) {
		t.Fatal("want off before the switch")
	}
	on = true
	if !c.dns01AllHostsOn(context.Background()) {
		t.Fatal("a changed setting must reach the next pass without a restart")
	}
	if New(nil, nil, nil).dns01AllHostsOn(context.Background()) {
		t.Fatal("no switch wired means off")
	}
}

func TestMissingDNS01ProviderIsReportedPerDomain(t *testing.T) {
	c := New(nil, nil, nil, WithDNS01AllHosts(func(context.Context) bool { return true }))
	c.noteMissingDNS01(context.Background(), map[string]string{"a.example.com": "web", "*.example.com": "web"}, true)
	got := c.issues.snapshot()
	if len(got) != 2 {
		t.Fatalf("conditions = %+v, want one per domain", got)
	}
	for _, cond := range got {
		if cond.Code != store.DomainCondDNS01Unavailable || cond.Severity != store.DomainConditionDegraded {
			t.Errorf("condition = %+v, want degraded dns01_unavailable", cond)
		}
	}
}
