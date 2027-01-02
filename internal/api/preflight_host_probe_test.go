package api

import (
	"errors"
	"net"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/preflight"
	"github.com/glincker/levelrail/internal/store"
)

// A caller who sees only part of the instance gets no loopback dial or image volume read.
func TestPreflightLimitsHostProbesForScopedCallers(t *testing.T) {
	f := newTeamFixture(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	port := l.Addr().(*net.TCPAddr).Port

	r := authedRequest(t, f.cookies[store.TeamRoleDeveloper], http.MethodPost, "/api/v1/preflight", "{}")
	env := f.rt.preflightEnv(preflight.Request{}, nil, f.rt.portHolderVisible(r), f.rt.preflightHostDetails(r))
	if !env.HideHostNumbers || env.ImageVolumes != nil || env.HostPortHolder == nil {
		t.Fatalf("scoped caller env = %+v", env)
	}
	if holder, inUse, err := env.HostPortHolder(t.Context(), "", port); !errors.Is(err, errPortHolderHidden) || inUse {
		t.Fatalf("port probe answered %q %v %v, want no dial", holder, inUse, err)
	}
}
