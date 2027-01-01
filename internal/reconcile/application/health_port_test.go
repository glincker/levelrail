package application

import (
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestHealthPort_PublishDriftAndBinding(t *testing.T) {
	desired := &store.DesiredService{Port: 80, Health: &store.ServiceHealth{
		Readiness: &store.ServiceProbe{Path: "/healthz", Port: 9090},
		Liveness:  &store.ServiceProbe{TCP: true, Port: 9090},
	}}

	got := healthPortBindings(desired)
	if len(got) != 1 || got[0].ContainerPort != 9090 || got[0].HostIP != "127.0.0.1" || got[0].HostPort != 0 {
		t.Fatalf("healthPortBindings() = %+v, want one ephemeral loopback binding for 9090", got)
	}

	app := docker.PortBinding{ContainerPort: 80, HostPort: 32001, HostIP: "127.0.0.1", Protocol: "tcp"}
	health := docker.PortBinding{ContainerPort: 9090, HostPort: 32000, HostIP: "127.0.0.1", Protocol: "tcp"}
	without := &docker.ContainerState{Running: true, Ports: []docker.PortBinding{app}}
	with := &docker.ContainerState{Running: true, Ports: []docker.PortBinding{health, app}}
	if !publishedPortDrifted(without, desired, "") {
		t.Error("a container without the health port must be recreated")
	}
	if publishedPortDrifted(with, desired, "") {
		t.Error("a container with both ports must be left alone")
	}
	if b, ok := AppBinding(with.Ports, desired); !ok || b.ContainerPort != 80 {
		t.Errorf("AppBinding() = %+v, %v, want the app port", b, ok)
	}

	noPort := &store.DesiredService{Health: desired.Health}
	if got := healthPortBindings(noPort); len(got) != 0 {
		t.Errorf("a service with no port published %+v", got)
	}
}
