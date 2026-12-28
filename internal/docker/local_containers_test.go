package docker

import (
	"context"
	"net/netip"
	"reflect"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

func TestLocalFromInspect(t *testing.T) {
	tests := []struct {
		name string
		resp container.InspectResponse
		want LocalContainer
	}{
		{
			name: "coolify proxy",
			resp: container.InspectResponse{
				Name:  "/coolify-proxy",
				State: &container.State{Running: true},
				HostConfig: &container.HostConfig{
					ExtraHosts:  []string{"host.docker.internal:host-gateway"},
					NetworkMode: "coolify",
				},
				Config:          &container.Config{Image: "traefik:v3.6", Cmd: []string{"--entrypoints.http.address=:80"}},
				Mounts:          []container.MountPoint{{Source: "/data/coolify/proxy", Destination: "/traefik"}},
				NetworkSettings: coolifyNetworkSettings(),
			},
			want: LocalContainer{
				Name: "coolify-proxy", Image: "traefik:v3.6", Running: true,
				Networks:  []LocalNetwork{{Name: "coolify", IP: "10.0.1.5", Gateway: "10.0.1.1"}},
				Ports:     []int{80, 443},
				Published: []int{80, 443},
				Mappings:  []PortMapping{{Private: 80, Public: 80}, {Private: 443, Public: 443}},
				Mounts:    []ContainerMount{{Source: "/data/coolify/proxy", Destination: "/traefik"}},
				Args:      []string{"--entrypoints.http.address=:80"}, ExtraHosts: []string{"host.docker.internal:host-gateway"},
				NetworkMode: "coolify",
			},
		},
		{
			name: "no config falls back to path and args",
			resp: container.InspectResponse{
				Name: "/p", Path: "traefik", Args: []string{"--x"},
			},
			want: LocalContainer{Name: "p", Args: []string{"traefik", "--x"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := localFromInspect(context.Background(), tt.resp); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestLocalFromSummaryMappings(t *testing.T) {
	s := container.Summary{
		Names: []string{"/nginx"}, Image: "nginx", State: "running",
		Ports:  []container.PortSummary{{PrivatePort: 80, PublicPort: 8081}, {PrivatePort: 80, PublicPort: 8081}, {PrivatePort: 9000}},
		Mounts: []container.MountPoint{{Source: "/etc/nginx", Destination: "/etc/nginx"}},
	}
	s.HostConfig.NetworkMode = "host"
	got := localFromSummary(s)
	want := LocalContainer{
		Name: "nginx", Image: "nginx", Running: true, Active: true, Ports: []int{80, 9000}, Published: []int{8081},
		Mappings: []PortMapping{{Private: 80, Public: 8081}}, Mounts: []ContainerMount{{Source: "/etc/nginx", Destination: "/etc/nginx"}},
		NetworkMode: "host",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func coolifyNetworkSettings() *container.NetworkSettings {
	ns := &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{"coolify": {IPAddress: netip.MustParseAddr("10.0.1.5"), Gateway: netip.MustParseAddr("10.0.1.1")}}}
	ns.Ports = network.PortMap{
		network.MustParsePort("80/tcp"):   {{HostIP: netip.MustParseAddr("0.0.0.0"), HostPort: "80"}, {HostIP: netip.MustParseAddr("::"), HostPort: "80"}},
		network.MustParsePort("443/tcp"):  {{HostIP: netip.MustParseAddr("0.0.0.0"), HostPort: "443"}},
		network.MustParsePort("8080/tcp"): nil,
	}
	return ns
}
