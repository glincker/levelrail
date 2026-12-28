package cloudconn

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/hetznerhub"
)

type fakeHetznerPorts struct {
	fw    hetznerhub.Firewall
	wrote []hetznerhub.FirewallRule
}

func (f *fakeHetznerPorts) Inventory(context.Context, string) ([]hetznerhub.Item, error) {
	return []hetznerhub.Item{{ID: "1", Name: "web", Attrs: map[string]string{"ipv4": "203.0.113.4", "firewall_ids": "9"}}}, nil
}

func (f *fakeHetznerPorts) GetFirewall(context.Context, string) (hetznerhub.Firewall, error) {
	return f.fw, nil
}

func (f *fakeHetznerPorts) SetFirewallRules(_ context.Context, _ string, rules []hetznerhub.FirewallRule) ([]hetznerhub.Action, error) {
	f.wrote = rules
	return nil, nil
}

func TestPortFixAddsOnlyMissingPortsAndKeepsRules(t *testing.T) {
	hz := &fakeHetznerPorts{fw: hetznerhub.Firewall{ID: "9", Rules: []hetznerhub.FirewallRule{
		{Direction: "in", Protocol: "tcp", Port: "22", SourceIPs: []string{"0.0.0.0/0"}},
		{Direction: "in", Protocol: "tcp", Port: "80", SourceIPs: []string{"0.0.0.0/0"}},
	}}}
	plan, err := PlanPortFix(context.Background(), []string{"203.0.113.4"}, hz, nil)
	if err != nil || plan.Status != PortFixMissing || len(plan.Missing) != 1 || plan.Missing[0] != 443 {
		t.Fatalf("plan = %+v, err = %v", plan, err)
	}
	if err := plan.Apply(context.Background(), hz, nil); err != nil {
		t.Fatal(err)
	}
	if len(hz.wrote) != 3 || hz.wrote[0].Port != "22" || hz.wrote[2].Port != "443" {
		t.Fatalf("wrote = %+v", hz.wrote)
	}
}

func TestPortFixIgnoresServersWithOtherAddresses(t *testing.T) {
	plan, err := PlanPortFix(context.Background(), []string{"198.51.100.1"}, &fakeHetznerPorts{}, nil)
	if err != nil || plan.Status != PortFixNoServer {
		t.Fatalf("plan = %+v, err = %v", plan, err)
	}
	if err := plan.Apply(context.Background(), nil, nil); err == nil {
		t.Fatal("apply must refuse a plan with nothing to add")
	}
}

func TestDigitalOceanReachCountsTaggedDroplets(t *testing.T) {
	fw := dohub.Firewall{ID: "f", DropletIDs: []int64{1}, Tags: []string{"web"}}
	droplets := []dohub.Item{{ID: "1", Tags: []string{"web"}}, {ID: "2", Tags: []string{"web"}}, {ID: "3"}}
	if got := digitalOceanReach(fw, droplets); got != 2 {
		t.Fatalf("reach = %d, want 2", got)
	}
}

func TestPortFixSameNeedsTheWholePreview(t *testing.T) {
	p := PortFix{FirewallID: "9", Missing: []int{443}, SharedWith: 1}
	if !p.Same("9", []int{443}, 1) {
		t.Error("the preview itself was refused")
	}
	if p.Same("8", []int{443}, 1) || p.Same("9", []int{80, 443}, 1) || p.Same("9", []int{443}, 2) || p.Same("", nil, 0) {
		t.Error("a different plan was accepted")
	}
}
