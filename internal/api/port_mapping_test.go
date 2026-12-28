package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/portmap"
)

type fakePortRouter struct {
	assign int
	mapped []int
	// unmapErr is what a removal answers.
	unmapErr error
}

func (*fakePortRouter) Method() string { return portmap.MethodNATPMP }

func (f *fakePortRouter) Map(_ context.Context, m portmap.Mapping) (int, error) {
	f.mapped = append(f.mapped, m.External)
	if f.assign != 0 {
		return f.assign, nil
	}
	return m.External, nil
}

func (f *fakePortRouter) Unmap(context.Context, portmap.Mapping) error { return f.unmapErr }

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

func TestPortRemovalIsRetriedAndNeverRenewed(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.fixit.store = db
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	router := &fakePortRouter{unmapErr: errors.New("no answer")}
	old := discoverPortRouter
	discoverPortRouter = func(context.Context, portmap.Options) (portmap.Router, error) { return router, nil }
	t.Cleanup(func() { discoverPortRouter = old })
	state := func() portMappingState {
		t.Helper()
		st, err := rt.portMappingState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	open := portMappingState{Ports: []int{80, 443}, RenewedAt: time.Now()}
	if err := rt.savePortMappingState(ctx, open, "test"); err != nil {
		t.Fatal(err)
	}

	rec := serveMobile(rt, authedRequest(t, cookie, http.MethodDelete, "/api/v1/network/port-mapping", ""))
	if st := state(); rec.Code != http.StatusOK || !st.Removing || !slices.Equal(st.Ports, []int{80, 443}) || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("unconfirmed removal = %d %s, state %+v", rec.Code, rec.Body, st)
	}
	rt.renewPortMappings(ctx)
	if st := state(); len(router.mapped) != 0 || !st.Removing {
		t.Fatalf("a removed port was renewed: %v %+v", router.mapped, st)
	}
	router.unmapErr = nil
	rt.renewPortMappings(ctx)
	if st := state(); len(st.Ports) != 0 || st.Removing || st.LastError != "" {
		t.Fatalf("after the router confirmed: %+v", st)
	}

	router.unmapErr = errors.New("no answer")
	lapsed := portMappingState{Ports: []int{80}, Removing: true, RenewedAt: time.Now().Add(-48 * time.Hour)}
	if st := rt.removePorts(ctx, lapsed); len(st.Ports) != 0 {
		t.Fatalf("a lapsed lease is still listed: %+v", st)
	}
}
