package docker

import (
	"context"
	"errors"
	"strings"
	"testing"

	dockernetwork "github.com/moby/moby/api/types/network"
)

func TestCreateFixedSubnet(t *testing.T) {
	withNoHostPrefixes(t) // pins the host to 192.168.1.0/24
	pool, _, _ := ParseNetworkPool("10.99.0.0/16")
	for _, tc := range []struct {
		name, subnet string
		refused      bool
	}{
		{"free", "172.28.0.0/24", false},
		{"other network", "172.17.4.0/24", true},
		{"host route", "192.168.0.0/16", true},
		{"app pool", "10.99.200.0/24", true},
		{"podman default", "10.88.4.0/24", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := summary("172.17.0.0/16")
			other.Name = "someone-elses-net"
			api := &fakeNetAPI{existing: []dockernetwork.Summary{other}}
			err := (&poolAllocator{}).createFixed(context.Background(), api, &pool, UserNetwork{Name: "n", Subnet: tc.subnet}, nil)
			if errors.Is(err, ErrUserNetworkRefused) != tc.refused || (err != nil) != tc.refused {
				t.Fatalf("err = %v, want refused %v", err, tc.refused)
			}
			if err != nil && strings.Contains(err.Error(), other.Name) {
				t.Errorf("err = %v, names another network", err)
			}
			if made := len(api.created) == 1 && api.created[0] == tc.subnet; made == tc.refused {
				t.Fatalf("created %v", api.created)
			}
		})
	}
}

func TestMatchUserNetworkNeverAdoptsAnother(t *testing.T) {
	labels := map[string]string{"instance": "me", "owner": "shop"}
	want := UserNetwork{Name: "n", Subnet: "172.28.0.0/24"}
	good := summary("172.28.0.0/24").Network
	good.Driver, good.Labels = "bridge", labels
	if err := matchUserNetwork(good, want, labels); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*dockernetwork.Network){
		"no labels":    func(n *dockernetwork.Network) { n.Labels = nil },
		"other owner":  func(n *dockernetwork.Network) { n.Labels = map[string]string{"instance": "me", "owner": "blog"} },
		"other driver": func(n *dockernetwork.Network) { n.Driver = "macvlan" },
		"other subnet": func(n *dockernetwork.Network) { n.IPAM = summary("172.29.0.0/24").IPAM },
	} {
		have := good
		change(&have)
		if err := matchUserNetwork(have, want, labels); !errors.Is(err, ErrUserNetworkRefused) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
