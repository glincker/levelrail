package api

import (
	"context"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/portmap"
)

type fakePortRouter struct {
	assign int
	mapped []int
}

func (*fakePortRouter) Method() string { return portmap.MethodNATPMP }

func (f *fakePortRouter) Map(_ context.Context, m portmap.Mapping) (int, error) {
	f.mapped = append(f.mapped, m.External)
	if f.assign != 0 {
		return f.assign, nil
	}
	return m.External, nil
}

func (*fakePortRouter) Unmap(context.Context, portmap.Mapping) error { return nil }

func TestMapPortsRefusesAnotherExternalPort(t *testing.T) {
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	got, err := rt.mapPorts(ctx, &fakePortRouter{}, []int{80, 443})
	if err != nil || !slices.Equal(got, []int{80, 443}) {
		t.Fatalf("mapPorts = %v, %v", got, err)
	}
	got, err = rt.mapPorts(ctx, &fakePortRouter{assign: 8080}, []int{80})
	if err == nil || len(got) != 0 {
		t.Fatalf("mapPorts = %v, %v, want refusal", got, err)
	}
}
