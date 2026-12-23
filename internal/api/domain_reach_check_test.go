package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/reachability"
	"github.com/glincker/levelrail/internal/store"
)

type fakeReachSettings struct{ IngressSettingsStore }

func (fakeReachSettings) GetIngressSettings(context.Context) (store.IngressSettings, error) {
	return store.IngressSettings{}, nil
}

func TestOutsideReachCheckAndForwardAddressUnconfigured(t *testing.T) {
	rt := &Router{ingressSettings: fakeReachSettings{}, ingressBoundPorts: func() (int, int) { return 18080, 18443 }}

	got := rt.outsideReachCheck(t.Context(), reachability.DialbackOptions{})
	if got.Configured || len(got.Ports) != 2 || got.Ports[0].Port != 80 || got.Ports[1].Port != 443 {
		t.Fatalf("check = %+v", got)
	}
	if got.Ports[0].Result != reachability.ExternalNotChecked {
		t.Fatalf("unconfigured check claimed %q", got.Ports[0].Result)
	}
	if h, s := rt.listenPorts(); h != 18080 || s != 18443 {
		t.Fatalf("listen ports = %d %d", h, s)
	}
}
