package spec

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRuntimeNetworksValidate(t *testing.T) {
	ok := ServiceNetwork{Name: "backend", Subnet: "172.28.0.0/24", Gateway: "172.28.0.1", IPv4Address: "172.28.0.10", Aliases: []string{"db"}}
	mut := func(f func(*ServiceNetwork)) []ServiceNetwork {
		n := ok
		f(&n)
		return []ServiceNetwork{n}
	}
	cases := []struct {
		name string
		nets []ServiceNetwork
		want string
	}{
		{"valid", []ServiceNetwork{ok}, ""},
		{"alias only", []ServiceNetwork{{Name: "backend", Aliases: []string{"db"}}}, ""},
		{"bad name", mut(func(n *ServiceNetwork) { n.Name = "../x" }), "name: must be"},
		{"duplicate name", []ServiceNetwork{ok, {Name: "backend"}}, "duplicate"},
		{"public subnet", mut(func(n *ServiceNetwork) { n.Subnet = "8.8.8.0/24" }), "subnet"},
		{"wider than private range", mut(func(n *ServiceNetwork) { n.Subnet = "10.0.0.0/7" }), "subnet"},
		{"carrier grade range", mut(func(n *ServiceNetwork) { n.Subnet = "100.64.0.0/16" }), "subnet"},
		{"ipv6 subnet", mut(func(n *ServiceNetwork) { n.Subnet = "fd00::/64" }), "subnet"},
		{"host bits", mut(func(n *ServiceNetwork) { n.Subnet = "172.28.0.5/24" }), "172.28.0.0/24"},
		{"too small", mut(func(n *ServiceNetwork) { n.Subnet = "172.28.0.0/30" }), "/29"},
		{"gateway outside", mut(func(n *ServiceNetwork) { n.Gateway = "172.29.0.1" }), "gateway"},
		{"address outside", mut(func(n *ServiceNetwork) { n.IPv4Address = "172.29.0.1" }), "ipv4_address"},
		{"address is network", mut(func(n *ServiceNetwork) { n.IPv4Address = "172.28.0.0" }), "ipv4_address"},
		{"address is broadcast", mut(func(n *ServiceNetwork) { n.IPv4Address = "172.28.0.255" }), "ipv4_address"},
		{"address is implied gateway", mut(func(n *ServiceNetwork) { n.Gateway, n.IPv4Address = "", "172.28.0.1" }), "gateway"},
		{"address without subnet", mut(func(n *ServiceNetwork) { n.Subnet, n.Gateway = "", "" }), "needs a network with a subnet"},
		{"bad alias", mut(func(n *ServiceNetwork) { n.Aliases = []string{"a b"} }), "aliases"},
		{"overlap", []ServiceNetwork{ok, {Name: "two", Subnet: "172.28.0.0/20"}}, "overlaps"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := (&RuntimeOptions{Networks: tc.nets}).Sanitize()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "runtime.networks") {
				t.Fatalf("error = %v, want one naming runtime.networks and %q", err, tc.want)
			}
		})
	}
}

func TestParseNetworkSubnet_WidthAndMesh(t *testing.T) {
	cases := []struct {
		name, subnet, bits, mesh, want string
	}{
		{"widest allowed", "172.28.0.0/20", "", "", ""},
		{"too wide", "172.28.0.0/19", "", "", "/20 or smaller"},
		{"operator allows wider", "172.28.0.0/16", "16", "", ""},
		{"operator allows less", "172.28.0.0/22", "24", "", "/24 or smaller"},
		{"inside default mesh", "10.181.5.0/24", "", "", "overlaps 10.181.0.0/16"},
		{"contains the mesh", "10.0.0.0/8", "8", "", "overlaps 10.181.0.0/16"},
		{"inside configured mesh", "10.77.5.0/24", "", "10.77.0.0/16", "overlaps 10.77.0.0/16"},
		{"default range free when mesh moved", "10.181.5.0/24", "", "10.77.0.0/16", ""},
		{"invalid mesh value falls back", "10.181.5.0/24", "", "nope", "overlaps 10.181.0.0/16"},
		{"IPv6 mesh value falls back", "10.181.5.0/24", "", "fd00::/8", "overlaps 10.181.0.0/16"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envRuntimeNetworkBits, tc.bits)
			t.Setenv(envMeshCIDR, tc.mesh)
			_, err := ParseNetworkSubnet(tc.subnet)
			if tc.want == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

// Existing services carry no networks; their stored JSON and recreate key must
// not move, or an upgrade would recreate every container.
func TestRuntimeNetworksAbsentKeepsIdentity(t *testing.T) {
	r := &RuntimeOptions{DNS: []string{"1.1.1.1"}}
	if got, want := r.IdentityKey(), `{"dns":["1.1.1.1"]}`; got != want {
		t.Fatalf("identity = %s, want %s", got, want)
	}
	raw, err := json.Marshal(r)
	if err != nil || string(raw) != `{"dns":["1.1.1.1"]}` {
		t.Fatalf("json = %s, %v", raw, err)
	}
	if _, ok := r.ComposeKeys()["networks"]; ok {
		t.Fatal("networks exported although unset")
	}
	with := &RuntimeOptions{DNS: r.DNS, Networks: []ServiceNetwork{{Name: "a", Subnet: "10.9.0.0/24"}}}
	moved := &RuntimeOptions{DNS: r.DNS, Networks: []ServiceNetwork{{Name: "a", Subnet: "10.8.0.0/24"}}}
	if with.IdentityKey() == r.IdentityKey() || with.IdentityKey() == moved.IdentityKey() {
		t.Fatal("a network change must change the identity")
	}
}
