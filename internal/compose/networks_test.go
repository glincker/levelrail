package compose

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestNetworks_Applied(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: web:1
    networks:
      default: {}
      lan:
        ipv4_address: 172.28.5.10
        aliases: [front]
  api:
    image: api:1
    networks: [lan]
  plain:
    image: plain:1
networks:
  lan:
    driver: bridge
    ipam:
      config:
        - subnet: 172.28.5.0/24
          gateway: 172.28.5.1
`))
	if err != nil {
		t.Fatal(err)
	}
	services, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]spec.ServiceNetwork{
		"web:1":   {{Name: "lan", Subnet: "172.28.5.0/24", Gateway: "172.28.5.1", IPv4Address: "172.28.5.10", Aliases: []string{"front"}}},
		"api:1":   {{Name: "lan", Subnet: "172.28.5.0/24", Gateway: "172.28.5.1"}},
		"plain:1": nil,
	}
	if len(services) != len(want) {
		t.Fatalf("got %d services, want %d", len(services), len(want))
	}
	for _, s := range services {
		var got []spec.ServiceNetwork
		if s.Runtime != nil {
			got = s.Runtime.Networks
		}
		if !reflect.DeepEqual(got, want[s.Image]) {
			t.Errorf("%s networks = %+v, want %+v", s.Image, got, want[s.Image])
		}
	}
}

func TestDropFixedNetworks_KeepsAliases(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: web:1
    networks:
      lan:
        ipv4_address: 172.28.5.10
        aliases: [front]
  api:
    image: api:1
    networks: [lan]
networks:
  lan:
    ipam:
      config:
        - subnet: 172.28.5.0/24
          gateway: 172.28.5.1
`))
	if err != nil {
		t.Fatal(err)
	}
	f.DropFixedNetworks()
	services, _, err := ToDesiredServices("myapp-pr-7", f)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range services {
		for _, n := range s.Runtime.Networks {
			if n.Name != "lan" || n.Subnet != "" || n.Gateway != "" || n.IPv4Address != "" {
				t.Errorf("%s network = %+v, want lan without fixed values", s.Image, n)
			}
			if s.Image == "web:1" && !reflect.DeepEqual(n.Aliases, []string{"front"}) {
				t.Errorf("aliases = %v, want front", n.Aliases)
			}
		}
		if s.Image == "web:1" && len(s.Runtime.Networks) != 1 {
			t.Errorf("web networks = %+v, want lan", s.Runtime.Networks)
		}
	}
}

// Files that deployed before with only network names must keep the same service.
func TestNetworks_BareNamesChangeNothing(t *testing.T) {
	for name, networks := range map[string]string{
		"list":     "    networks: [front]\nnetworks:\n  front:\n",
		"map":      "    networks:\n      front:\nnetworks:\n  front:\n    driver: bridge\n",
		"external": "    networks: [front]\nnetworks:\n  front:\n    external: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			f, err := Parse([]byte("services:\n  web:\n    image: web:1\n" + networks))
			if err != nil {
				t.Fatal(err)
			}
			services, _, err := ToDesiredServices("myapp", f)
			if err != nil {
				t.Fatal(err)
			}
			if services[0].Runtime != nil {
				t.Errorf("Runtime = %+v, want nil", services[0].Runtime)
			}
		})
	}
}

func TestNetworks_Refused(t *testing.T) {
	const lan = "networks:\n  lan:\n    ipam:\n      config:\n        - subnet: 172.28.5.0/24\n"
	member := func(body string) string {
		return "services:\n  web:\n    image: web:1\n    networks:\n      lan:\n        " + body + "\n"
	}
	tests := []struct{ name, file, want string }{
		{"macvlan", member("aliases: [a]") + "networks:\n  lan:\n    driver: macvlan\n", "networks.lan.driver: only bridge"},
		{"host driver", member("aliases: [a]") + "networks:\n  lan:\n    driver: host\n", "networks.lan.driver: only bridge"},
		{"driver options", member("aliases: [a]") + "networks:\n  lan:\n    driver_opts:\n      com.docker.network.bridge.name: docker0\n", "networks.lan.driver_opts"},
		{"public subnet", member("aliases: [a]") + strings.Replace(lan, "172.28.5.0/24", "8.8.8.0/24", 1), "networks.lan.ipam.config.subnet"},
		{"two pools", member("aliases: [a]") + lan + "        - subnet: 172.28.6.0/24\n", "networks.lan.ipam.config"},
		{"subnets overlap", member("aliases: [a]") + lan + "  wan:\n    ipam:\n      config:\n        - subnet: 172.28.0.0/20\n", "overlaps networks."},
		{"address outside", member("ipv4_address: 172.28.6.10") + lan, "networks.lan.ipv4_address"},
		{"address of the gateway", member("ipv4_address: 172.28.5.1") + lan, "networks.lan.ipv4_address"},
		{"address without subnet", member("ipv4_address: 172.28.5.10") + "networks:\n  lan:\n", "networks.lan.ipv4_address"},
		{"undeclared", member("aliases: [a]"), "not declared"},
		{"external", member("aliases: [a]") + "networks:\n  lan:\n    external: true\n", "external network"},
		{"replicas", member("ipv4_address: 172.28.5.10") + "    deploy:\n      replicas: 2\n" + lan, "replica"},
		{"address twice", member("ipv4_address: 172.28.5.10") + "  api:\n    image: api:1\n    networks:\n      lan:\n        ipv4_address: 172.28.5.10\n" + lan, "already used by service"},
		{"alias of a service", member("aliases: [api]") + "  api:\n    image: api:1\n" + lan, "name of another service"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse([]byte(tt.file))
			if err != nil {
				t.Fatalf("Parse() error = %v, a stored file must still parse", err)
			}
			_, _, err = ToDesiredServices("myapp", f)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("ToDesiredServices() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestNetworks_ReplicaFixedAddressFailsValidate(t *testing.T) {
	const doc = "services:\n  web:\n    image: web:1\n    scale: ${N}\n    networks:\n      lan:\n        ipv4_address: 172.28.5.10\nnetworks:\n  lan:\n    ipam:\n      config:\n        - subnet: 172.28.5.0/24\n"
	for n, refused := range map[string]bool{"1": false, "2": true} {
		f, err := Parse([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		f.InterpVars = map[string]string{"N": n}
		if err := f.Validate(); (err != nil) != refused {
			t.Errorf("N=%s: Validate() error = %v, want refused %v", n, err, refused)
		}
	}
}

func TestExtraHosts_EqualsForm(t *testing.T) {
	f, err := Parse([]byte("services:\n  web:\n    image: x\n    extra_hosts: [\"h=10.0.0.1\", \"g=::1\", \"k:10.0.0.2\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"h:10.0.0.1", "g:::1", "k:10.0.0.2"}
	if got := []string(f.Services["web"].ExtraHosts); !slices.Equal(got, want) {
		t.Fatalf("ExtraHosts = %q, want %q", got, want)
	}
}
