package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func overlapService(overlap *bool) *store.DesiredService {
	d := &store.DesiredService{Name: "web", Image: "app:1", Replicas: 1, Volumes: []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}}
	if overlap != nil {
		d.Runtime = &spec.RuntimeOptions{VolumeOverlap: overlap}
	}
	return d
}

func TestHoldsExclusiveData_Overlap(t *testing.T) {
	ctx := context.Background()
	yes, no := true, false
	flip := func(v bool) Option { return WithStopFirstDefault(func(context.Context) bool { return v }) }
	cases := []struct {
		name string
		opts []Option
		svc  *store.DesiredService
		want bool
	}{
		{"default stops first", nil, overlapService(nil), true},
		{"opt-out overlaps", nil, overlapService(&yes), false},
		{"setting off overlaps", []Option{flip(false)}, overlapService(nil), false},
		{"setting on stops first", []Option{flip(true)}, overlapService(nil), true},
		{"service overlap wins over setting on", []Option{flip(true)}, overlapService(&yes), false},
		{"service stop wins over setting off", []Option{flip(false)}, overlapService(&no), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := New("web", &fakeStore{svc: tc.svc}, newFakeRuntime(0), tc.opts...)
			if got := c.holdsExclusiveData(ctx, tc.svc); got != tc.want {
				t.Fatalf("holdsExclusiveData = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHoldsExclusiveData_StatelessAndScaledIgnoreSetting(t *testing.T) {
	c := New("web", &fakeStore{}, newFakeRuntime(0))
	scaled := overlapService(nil)
	scaled.Replicas = 2
	if c.holdsExclusiveData(context.Background(), scaled) {
		t.Fatal("two replicas must not stop first")
	}
	if c.holdsExclusiveData(context.Background(), &store.DesiredService{Name: "web", Image: "app:1", Replicas: 1}) {
		t.Fatal("no writable data must not stop first")
	}
}

func TestLooksStateful(t *testing.T) {
	for image, want := range map[string]bool{
		"postgres:16": true, "docker.io/library/redis:7": true, "bitnami/kafka@sha256:ab": true,
		"ghcr.io/acme/web:1": false, "nginx": false,
	} {
		if got := looksStateful(image); got != want {
			t.Errorf("looksStateful(%q) = %v, want %v", image, got, want)
		}
	}
}

func TestStopFirstCause(t *testing.T) {
	port := 5432
	vol := []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}
	cases := []struct {
		name string
		svc  store.DesiredService
		on   bool
		want string
	}{
		{"stateless", store.DesiredService{Replicas: 1}, true, ""},
		{"volume", store.DesiredService{Replicas: 1, Volumes: vol}, true, StopFirstVolume},
		{"volume, default off", store.DesiredService{Replicas: 1, Volumes: vol}, false, ""},
		{"pinned port", store.DesiredService{Replicas: 1, Port: 5432, HostPort: &port}, false, StopFirstPort},
		{"fixed address", store.DesiredService{Replicas: 1, Runtime: &spec.RuntimeOptions{Networks: []spec.ServiceNetwork{{Name: "lan", Subnet: "10.99.1.0/24", IPv4Address: "10.99.1.10"}}}}, false, StopFirstAddress},
		{"recreate", store.DesiredService{Replicas: 3, Strategy: strategyRecreate}, false, StopFirstRecreate},
	}
	for _, tc := range cases {
		if got := StopFirstCause(&tc.svc, tc.on); got != tc.want {
			t.Errorf("%s: cause = %q, want %q", tc.name, got, tc.want)
		}
	}
}
