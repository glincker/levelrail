package simdocker

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestStopPointKeepsDaemonState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		arm     func(*Runtime)
		running bool
	}{
		{name: "before the start", arm: func(r *Runtime) { r.StopBefore(2) }},
		{name: "answer lost", arm: func(r *Runtime) { r.StopAfter(2) }, running: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			r := New()
			tc.arm(r)
			id, err := r.Create(ctx, docker.ContainerSpec{Name: "app-1", Image: "img"})
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if err := r.Start(ctx, id); !errors.Is(err, ErrStopped) {
				t.Fatalf("start error = %v, want ErrStopped", err)
			}
			if _, err := r.InspectByName(ctx, "app-1"); !errors.Is(err, ErrStopped) {
				t.Fatalf("call after stop = %v, want ErrStopped", err)
			}
			r.Resume()
			got, err := r.InspectByName(ctx, "app-1")
			if err != nil || got == nil || got.Running != tc.running {
				t.Fatalf("state = %+v, %v; want running %v", got, err, tc.running)
			}
			if log := r.Calls(); len(log) != 4 || log[1].String() != "2 Start app-1" {
				t.Fatalf("calls = %v", log)
			}
		})
	}
}

func TestDaemonRefusals(t *testing.T) {
	ctx := context.Background()
	r := New()
	spec := docker.ContainerSpec{Name: "a", Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: 8080}}}
	a, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := r.Create(ctx, spec); err == nil {
		t.Fatal("duplicate name was accepted")
	}
	spec.Name = "b"
	b, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatalf("create b: %v", err)
	}
	if err := r.Start(ctx, a); err != nil {
		t.Fatalf("start a: %v", err)
	}
	if err := r.Start(ctx, b); err == nil {
		t.Fatal("a held host port was published twice")
	}
	if err := r.Remove(ctx, a, false); err == nil {
		t.Fatal("removed a running container without force")
	}
}
