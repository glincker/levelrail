package ingress

import (
	"net"
	"slices"
	"testing"
)

func iface(name, ip string) InterfaceAddr {
	return InterfaceAddr{Interface: name, IP: net.ParseIP(ip)}
}

func TestClassifyNAT(t *testing.T) {
	for name, tc := range map[string]struct {
		public string
		addrs  []InterfaceAddr
		want   NATClass
	}{
		"direct":                  {"203.0.113.7", []InterfaceAddr{iface("eth0", "203.0.113.7")}, NATDirect},
		"forwarded":               {"203.0.113.7", []InterfaceAddr{iface("ens3", "10.0.0.5"), iface("docker0", "172.17.0.1")}, NATForwarded},
		"carrier uplink":          {"203.0.113.7", []InterfaceAddr{iface("wwan0", "100.72.1.9"), iface("docker0", "172.17.0.1")}, NATCarrier},
		"overlay is not carrier":  {"203.0.113.7", []InterfaceAddr{iface("eth0", "10.0.0.5"), iface("tailscale0", "100.101.1.1")}, NATForwarded},
		"carrier public override": {"100.64.3.4", nil, NATCarrier},
		"no public":               {"", []InterfaceAddr{iface("eth0", "192.168.1.5")}, NATNone},
		"private as public":       {"192.168.1.5", nil, NATNone},
		"hostname":                {"example.org", nil, NATNone},
	} {
		if got := ClassifyNAT(tc.public, tc.addrs); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestLANAddresses(t *testing.T) {
	addrs := []InterfaceAddr{
		iface("eth0", "192.168.1.5"), iface("eth1", "10.0.0.5"), iface("docker0", "172.17.0.1"),
		{Interface: "x0", IP: net.ParseIP("10.8.0.1"), PointToPoint: true}, iface("eth2", "203.0.113.7"),
	}
	if got := LANAddresses([]string{"auto"}, addrs); !slices.Equal(got, []string{"192.168.1.5", "10.0.0.5"}) {
		t.Errorf("auto = %v", got)
	}
	if got := LANAddresses([]string{"172.20.0.9", "8.8.8.8", "172.20.0.9"}, addrs); !slices.Equal(got, []string{"172.20.0.9"}) {
		t.Errorf("listed = %v", got)
	}
}

func TestLANAddressesAutoSelection(t *testing.T) {
	var addrs []InterfaceAddr
	for i, name := range []string{"bridge100", "vboxnet0", "incusbr0", "cilium_host", "nerdctl0", "weave", "vxlan.calico"} {
		addrs = append(addrs, InterfaceAddr{Interface: name, IP: net.IPv4(10, 1, 0, byte(i+1))})
	}
	addrs = append(addrs, iface("eth1", "10.0.0.5"), InterfaceAddr{Interface: "eth0", IP: net.ParseIP("192.168.1.5"), DefaultRoute: true})
	if got := LANAddresses(nil, addrs); !slices.Equal(got, []string{"192.168.1.5", "10.0.0.5"}) {
		t.Errorf("auto = %v", got)
	}
	contained := []InterfaceAddr{{Interface: "eth0", IP: net.ParseIP("172.17.0.2"), DefaultRoute: true, InContainer: true}}
	if got := LANAddresses(nil, contained); len(got) != 0 {
		t.Errorf("auto in a container = %v", got)
	}
	if got := LANAddresses([]string{"192.168.9.9"}, contained); !slices.Equal(got, []string{"192.168.9.9"}) {
		t.Errorf("listed in a container = %v", got)
	}
}
