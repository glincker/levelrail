package appreach

import (
	"net/netip"
	"testing"

	"github.com/glincker/levelrail/internal/edgefw"
)

func TestViewNeverHidesAnOpening(t *testing.T) {
	const host = "a.example.com"
	block := Spec{Preset: PresetLocal}.Rules("a", host)
	allow := func(scope string, c ...edgefw.Condition) edgefw.Rule {
		return edgefw.Rule{Enabled: true, Scope: scope, Action: edgefw.ActionAllow, Conditions: c}
	}
	ip := func(v string) edgefw.Condition {
		return edgefw.Condition{Field: edgefw.FieldIP, Op: edgefw.OpInCIDR, Value: v}
	}
	for _, tc := range []struct {
		name  string
		front []edgefw.Rule
		want  Reach
	}{
		{"local only", nil, ReachLocal},
		{"earlier allow for one address", []edgefw.Rule{allow("", ip("198.51.100.7"))}, ReachAddresses},
		{"earlier allow for everyone", []edgefw.Rule{allow("")}, ReachInternet},
		{"earlier allow for half the internet", []edgefw.Rule{allow("", ip("0.0.0.0/0"))}, ReachInternet},
		{"allow for another host", []edgefw.Rule{allow("b.example.com")}, ReachLocal},
	} {
		if got := View(append(tc.front, block...), host).Reach(); got != tc.want {
			t.Errorf("%s: reach = %s, want %s", tc.name, got, tc.want)
		}
	}
	v4 := edgefw.Rule{Enabled: true, Action: edgefw.ActionDeny, Conditions: []edgefw.Condition{ip("0.0.0.0/0")}}
	if got := View([]edgefw.Rule{v4}, host).Reach(); got != ReachInternet {
		t.Errorf("blocking IPv4 alone reads as %s, but IPv6 is still open", got)
	}
}

func TestCurrentReadsBackWhatRulesSay(t *testing.T) {
	addrs, err := ParseAddresses([]string{"198.51.100.7", "2001:db8::/32"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Preset{PresetLocal, PresetAddresses} {
		want := Spec{Preset: p, Addresses: addrs, OpenPaths: []string{"/hooks/*", "/ping"}}
		rules := append(want.Rules("a", "a.example.com"), want.Rules("a", "b.example.com")...)
		got := Current(rules, "a")
		if got.Preset != p || len(got.Addresses) != 2 || len(got.OpenPaths) != 2 {
			t.Errorf("%s reads back as %+v", p, got)
		}
		for i := range rules {
			if err := edgefw.ValidateRule(&rules[i]); err != nil {
				t.Errorf("rule %q is refused: %v", rules[i].Name, err)
			}
		}
	}
}

func TestLocalPresetLeavesOutThisServer(t *testing.T) {
	s := Spec{Preset: PresetLocal, Containers: []netip.Prefix{netip.MustParsePrefix("10.88.0.0/14"), netip.MustParsePrefix("192.168.16.0/20")}}
	for ip, want := range map[string]bool{
		"127.0.0.1": false, "::1": false, "172.17.0.1": false, "10.88.0.1": false, "10.91.255.255": false, "192.168.16.2": false,
		"10.87.255.255": true, "10.92.0.1": true, "192.168.1.20": true, "192.168.32.1": true, "fd00::1": true,
	} {
		if got := Covers(s.Allowed(), netip.MustParseAddr(ip)); got != want {
			t.Errorf("local lets %s in = %v, want %v", ip, got, want)
		}
	}
	if got := Current(s.Rules("a", "a.example.com"), "a"); got.Preset != PresetLocal || len(got.Addresses) != 0 {
		t.Errorf("reads back as %+v", got)
	}
}

func TestAllowedKeepsAWiderRange(t *testing.T) {
	addrs, err := ParseAddresses([]string{"10.0.0.0/24", "10.0.0.0/7", "10.0.0.9"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Preset{PresetLocal, PresetAddresses} {
		got := Spec{Preset: p, Addresses: addrs}.Allowed()
		if !Covers(got, netip.MustParseAddr("11.1.1.1")) {
			t.Errorf("%s dropped 10.0.0.0/7: %v", p, got)
		}
	}
	if got := (Spec{Preset: PresetAddresses, Addresses: addrs}).Allowed(); len(got) != 2 {
		t.Errorf("a covered address is listed again: %v", got)
	}
}
