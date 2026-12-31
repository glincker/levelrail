package compose

import (
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestNetworks_RealWorld(t *testing.T) {
	const (
		back  = "172.28.10.0/24"
		front = "172.28.11.0/24"
	)
	backNet := func(addr string, aliases ...string) spec.ServiceNetwork {
		return spec.ServiceNetwork{Name: "backend", Subnet: back, IPv4Address: addr, Aliases: aliases}
	}
	frontNet := spec.ServiceNetwork{Name: "frontend", Subnet: front}
	const backendDef = `
networks:
  backend:
    ipam:
      config:
        - subnet: 172.28.10.0/24
`
	tests := []struct {
		name string
		file string
		// want is keyed by image; wantErr, when set, must appear in the refusal.
		want    map[string][]spec.ServiceNetwork
		wantErr []string
		notice  string
	}{
		{
			name: "web and db on a private network",
			file: `
services:
  web:
    image: web
    depends_on: [db]
    networks: [backend]
  db:
    image: db
    networks: [backend]
networks:
  backend:
    driver: bridge
    internal: true
    ipam:
      config:
        - subnet: 172.28.10.0/24
`,
			want:   map[string][]spec.ServiceNetwork{"web": {backNet("")}, "db": {backNet("")}},
			notice: "networks.backend.internal",
		},
		{
			name: "frontend backend split with static addresses",
			file: `
services:
  proxy:
    image: proxy
    networks:
      - frontend
  api:
    image: api
    networks:
      frontend:
      backend:
        ipv4_address: 172.28.10.5
        aliases: [api-internal, api-internal, api]
  db:
    image: db
    networks:
      backend:
        ipv4_address: 172.28.10.6
networks:
  frontend:
    ipam:
      config:
        - subnet: 172.28.11.0/24
  backend:
    ipam:
      driver: default
      config:
        - subnet: 172.28.10.0/24
`,
			want: map[string][]spec.ServiceNetwork{
				"proxy": {frontNet},
				"api":   {backNet("172.28.10.5", "api-internal"), frontNet},
				"db":    {backNet("172.28.10.6")},
			},
		},
		{
			name: "default network with a subnet covers a service naming none",
			file: `
services:
  web:
    image: web
networks:
  default:
    ipam:
      config:
        - subnet: 172.28.12.0/24
`,
			want: map[string][]spec.ServiceNetwork{"web": {{Name: "default", Subnet: "172.28.12.0/24"}}},
		},
		{
			name: "external network is not joined",
			file: `
services:
  web:
    image: web
    networks: [proxy-net]
networks:
  proxy-net:
    external: true
    name: traefik_public
`,
			want:   map[string][]spec.ServiceNetwork{"web": nil},
			notice: "networks.proxy-net.external",
		},
		{
			name: "anchors and merge keys",
			file: `
x-net: &net
  backend:
    aliases: [store]
x-base: &base
  image: api
  networks: *net
services:
  api:
    <<: *base
  db:
    image: db
    networks:
      <<: *net
` + backendDef,
			want: map[string][]spec.ServiceNetwork{"api": {backNet("", "store")}, "db": {backNet("", "store")}},
		},
		{
			name: "extends carries the membership",
			file: `
services:
  base:
    image: base
    networks:
      backend:
        aliases: [workers]
  worker:
    extends:
      service: base
    image: worker
` + backendDef,
			want: map[string][]spec.ServiceNetwork{"base": {backNet("", "workers")}, "worker": {backNet("", "workers")}},
		},
		{
			name: "short extends carries the membership",
			file: `
services:
  base:
    image: base
    networks:
      backend:
        aliases: [workers]
  worker:
    extends: base
    image: worker
` + backendDef,
			want: map[string][]spec.ServiceNetwork{"base": {backNet("", "workers")}, "worker": {backNet("", "workers")}},
		},
		{
			name:    "short extends of a missing service",
			file:    "services:\n  web:\n    image: web\n    extends: nope\n",
			wantErr: []string{`service "web": extends service "nope" is not defined`},
		},
		{
			name: "unsupported attachment keys are noted",
			file: `
services:
  web:
    image: web
    networks:
      backend:
        ipv6_address: fd00::5
        priority: 10
` + backendDef,
			want:   map[string][]spec.ServiceNetwork{"web": {backNet("")}},
			notice: "networks.backend.ipv6_address",
		},
		{
			name:    "scalar service networks",
			file:    "services:\n  web:\n    image: web\n    networks: backend\n",
			wantErr: []string{"networks: must be a list or map"},
		},
		{
			name:    "top level networks as a list",
			file:    "services:\n  web:\n    image: web\nnetworks: [backend]\n",
			wantErr: []string{"compose: parse"},
		},
		{
			name:    "network definition is a string",
			file:    "services:\n  web:\n    image: web\nnetworks:\n  backend: bridge\n",
			wantErr: []string{"networks.backend: must be a mapping"},
		},
		{
			name:    "service names an undeclared network",
			file:    "services:\n  web:\n    image: web\n    networks: [bakcend]\n" + backendDef,
			wantErr: []string{`service "web": networks.bakcend: the network is not declared`},
		},
		{
			name: "default network needs no declaration",
			file: "services:\n  web:\n    image: web\n    networks: [default]\n",
			want: map[string][]spec.ServiceNetwork{"web": nil},
		},
		{
			name:    "attachment is a string",
			file:    "services:\n  web:\n    image: web\n    networks:\n      backend: 172.28.10.5\n" + backendDef,
			wantErr: []string{`service "web": networks.backend: must be a mapping`},
		},
		{
			name:    "aliases is a string",
			file:    "services:\n  web:\n    image: web\n    networks:\n      backend:\n        aliases: api\n" + backendDef,
			wantErr: []string{"networks.backend.aliases: must be a list"},
		},
		{
			name:    "alias is not a host name",
			file:    "services:\n  web:\n    image: web\n    networks:\n      backend:\n        aliases: ['bad name']\n" + backendDef,
			wantErr: []string{"networks.backend.aliases: must be host names"},
		},
		{
			name:    "address is not an address",
			file:    "services:\n  web:\n    image: web\n    networks:\n      backend:\n        ipv4_address: 5\n" + backendDef,
			wantErr: []string{"networks.backend.ipv4_address: must be an IPv4 address"},
		},
		{
			name:    "ipam is a list",
			file:    "services:\n  web:\n    image: web\nnetworks:\n  backend:\n    ipam: [a]\n",
			wantErr: []string{"networks.backend.ipam: must be a mapping"},
		},
		{
			name:    "subnet with host bits",
			file:    "services:\n  web:\n    image: web\n" + strings.Replace(backendDef, "10.0/24", "10.7/24", 1),
			wantErr: []string{"networks.backend.ipam.config.subnet: must start at the network address"},
		},
		{
			name:    "gateway without subnet",
			file:    "services:\n  web:\n    image: web\nnetworks:\n  backend:\n    ipam:\n      config:\n        - gateway: 172.28.10.1\n",
			wantErr: []string{"networks.backend.ipam.config.gateway: needs a subnet"},
		},
		{
			name:    "ip_range and ipv6 subnet",
			file:    "services:\n  web:\n    image: web\nnetworks:\n  backend:\n    ipam:\n      config:\n        - subnet: fd00::/64\n          ip_range: 172.28.10.0/28\n",
			wantErr: []string{"networks.backend.ipam.config.ip_range", "networks.backend.ipam.config.subnet: must be an IPv4 subnet"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse([]byte(tt.file))
			var got map[string][]spec.ServiceNetwork
			var notices []Notice
			if err == nil {
				services, _, convErr := ToDesiredServices("shop", f)
				err = convErr
				got = map[string][]spec.ServiceNetwork{}
				for _, s := range services {
					got[s.Image] = nil
					if s.Runtime != nil {
						got[s.Image] = s.Runtime.Networks
					}
				}
				notices = f.Notices()
			}
			if len(tt.wantErr) > 0 {
				for _, want := range tt.wantErr {
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Errorf("error = %v, want %q", err, want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("networks = %+v, want %+v", got, tt.want)
			}
			if tt.notice == "" {
				return
			}
			for _, n := range notices {
				if strings.Contains(n.Message, tt.notice) {
					return
				}
			}
			t.Errorf("notices = %+v, want one naming %q", notices, tt.notice)
		})
	}
}

func TestStripFixedNetworks(t *testing.T) {
	tests := []struct{ name, file string }{
		{"plain", "services:\n  web:\n    image: web\n    networks:\n      backend:\n        ipv4_address: 172.28.10.5\n        aliases: [front]\nnetworks:\n  backend:\n    ipam:\n      config:\n        - subnet: 172.28.10.0/24\n"},
		{"anchors and merge keys", "x-ask: &ask\n  ipv4_address: 172.28.10.5\nx-def: &def\n  ipam:\n    config:\n      - subnet: 172.28.10.0/24\nx-svc: &svc\n  image: web\n  networks:\n    backend:\n      <<: [*ask]\n      aliases: [front]\nservices:\n  web:\n    <<: *svc\nnetworks:\n  backend:\n    <<: *def\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := StripFixedNetworks([]byte(tt.file))
			if err != nil {
				t.Fatal(err)
			}
			f, err := Parse(out)
			if err != nil {
				t.Fatal(err)
			}
			services, _, err := ToDesiredServices("copy", f)
			if err != nil {
				t.Fatal(err)
			}
			want := []spec.ServiceNetwork{{Name: "backend", Aliases: []string{"front"}}}
			if services[0].Runtime == nil || !reflect.DeepEqual(services[0].Runtime.Networks, want) {
				t.Errorf("runtime = %+v, want networks %+v", services[0].Runtime, want)
			}
		})
	}
	const bare = "# kept\nservices:\n  web:\n    image: web\n    networks: [front]\nnetworks:\n  front:\n"
	if out, err := StripFixedNetworks([]byte(bare)); err != nil || string(out) != bare {
		t.Errorf("file with nothing fixed changed: %q, err = %v", out, err)
	}
}
