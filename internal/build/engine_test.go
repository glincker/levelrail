package build

import (
	"context"
	"errors"
	"testing"

	"github.com/moby/moby/api/types/system"
	dockerclient "github.com/moby/moby/client"
)

type fakeEngine struct {
	v   dockerclient.ServerVersionResult
	err error
}

func (f fakeEngine) ServerVersion(context.Context, dockerclient.ServerVersionOptions) (dockerclient.ServerVersionResult, error) {
	return f.v, f.err
}

func TestCheckEngine(t *testing.T) {
	podman := dockerclient.ServerVersionResult{Components: []system.ComponentVersion{{Name: "Podman Engine"}}}
	docker := dockerclient.ServerVersionResult{Components: []system.ComponentVersion{{Name: "Engine"}}}
	tests := []struct {
		name string
		eng  fakeEngine
		want error
	}{
		{"podman component", fakeEngine{v: podman}, ErrBuildEngineUnsupported},
		{"docker", fakeEngine{v: docker}, nil},
		{"lookup error passes through", fakeEngine{err: errors.New("down")}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{engine: tt.eng}
			if got := c.checkEngine(context.Background()); !errors.Is(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
