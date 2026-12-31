package api

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/preflight"
	"github.com/glincker/levelrail/internal/store"
)

func scopedCtx(scope *teamScope) context.Context {
	return context.WithValue(context.Background(), teamScopeKey{}, scope)
}

type failingMeshPaths struct{}

func (failingMeshPaths) Path(context.Context, string) (meshpath.Path, error) {
	return meshpath.Path{}, errors.New("wg0 10.9.0.1 refused")
}

func TestPreflightGPUErrorHidesHoldersFromTenants(t *testing.T) {
	rt, db := newModelsTestRouter(t)
	seedGPUNode(t, db, "n1", gpuInfoN(1, true))
	seedGPUApp(t, db, "theirs", "n1", store.ServiceGPU{Count: 1})
	// No count asks for every GPU, the refusal that names the holders.
	mine := &store.DesiredService{Name: "mine", Resources: &store.ServiceResources{GPU: &store.ServiceGPU{}}}

	claim, ok := models.ServiceClaim(*mine)
	if !ok {
		t.Fatal("no claim")
	}

	for name, tc := range map[string]struct {
		ctx    context.Context
		detail bool
	}{
		"tenant":   {scopedCtx(&teamScope{}), false},
		"unknown":  {context.Background(), false},
		"instance": {scopedCtx(&teamScope{instance: true}), true},
		"root":     {scopedCtx(nil), true},
	} {
		t.Run(name, func(t *testing.T) {
			msg, err := rt.gpuPlacementError(tc.ctx, mine, "n1")
			if err != nil {
				t.Fatal(err)
			}
			env := rt.preflightEnv(tc.ctx, preflight.Request{Name: "mine", NodeID: "n1", GPU: true}, nil, nil)
			fitErr := env.GPUFit(tc.ctx, "n1")
			planner, err := rt.newGPUPlanner(tc.ctx)
			if err != nil {
				t.Fatal(err)
			}
			_, pickErr := planner.spread([]store.Node{{ID: "n1", Schedulable: true, Status: store.NodeStatusOnline}}, nil, "",
				claim)
			if fitErr == nil || pickErr == nil {
				t.Fatalf("fit = %v, spread = %v, want both refused", fitErr, pickErr)
			}
			for _, got := range []string{msg, fitErr.Error()} {
				if strings.Contains(got, "theirs") != tc.detail {
					t.Fatalf("holder named = %v in %q", !tc.detail, got)
				}
				if !tc.detail && !strings.Contains(got, "not enough GPU capacity") {
					t.Fatalf("message = %q", got)
				}
			}
			if !tc.detail && pickErr.Error() != "not enough GPU capacity" {
				t.Fatalf("spread = %q", pickErr)
			}
		})
	}
}

func TestPreflightWithholdsHostFactsFromTenants(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.meshPaths = failingMeshPaths{}
	tenant, root := scopedCtx(&teamScope{}), scopedCtx(nil)

	env := rt.preflightEnv(tenant, preflight.Request{}, nil, nil)
	if env.PublicIP != nil || env.FreeDisk != nil || env.Memory != nil || env.ImageVolumes != nil {
		t.Fatal("a tenant was given host probes")
	}
	env = rt.preflightEnv(root, preflight.Request{}, nil, nil)
	if env.PublicIP == nil || env.FreeDisk == nil || env.Memory == nil {
		t.Fatal("an instance caller lost its host probes")
	}
	if usable, reason := rt.preflightMesh(tenant, "remote"); usable || reason != "" {
		t.Fatalf("tenant mesh = %v %q", usable, reason)
	}
	if _, reason := rt.preflightMesh(root, "remote"); !strings.Contains(reason, "10.9.0.1") {
		t.Fatalf("root mesh reason = %q", reason)
	}
}

func TestPreflightHostPortDoesNotDialForTenants(t *testing.T) {
	rt, _ := newTestRouter(t)
	prev := hostListeningPorts
	hostListeningPorts = func() []int { return nil }
	t.Cleanup(func() { hostListeningPorts = prev })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	tenant, root := scopedCtx(&teamScope{}), scopedCtx(nil)

	if _, inUse, err := rt.hostPortHolder(root, "", port, nil, nil); err != nil || !inUse {
		t.Fatalf("root = %v %v, want in use", inUse, err)
	}
	if _, inUse, err := rt.hostPortHolder(tenant, "", port, nil, nil); err != nil || inUse {
		t.Fatalf("tenant = %v %v, want no dial", inUse, err)
	}
}

func TestPreflightCapsCheckedDomains(t *testing.T) {
	t.Setenv("APP_PREFLIGHT_MAX_DOMAINS", "2")
	lookups := 0
	env := preflight.Env{Limits: preflight.LimitsFromEnv(), LookupHost: func(context.Context, string) ([]string, error) {
		lookups++
		return []string{"192.0.2.1"}, nil
	}}
	rep := preflight.Run(context.Background(), preflight.Request{Domains: []string{"a.test", "b.test", "c.test", "d.test"}, IsLocalNode: true}, env)
	if lookups != 2 {
		t.Fatalf("lookups = %d, want 2", lookups)
	}
	for _, c := range rep.Checks {
		if c.ID == "domains_skipped" && c.Status == preflight.StatusWarn {
			return
		}
	}
	t.Fatalf("no skipped domains warning in %+v", rep.Checks)
}
