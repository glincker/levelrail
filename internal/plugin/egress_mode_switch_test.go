package plugin

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/plugin/egress"
)

// replacingDocker reports a replaced network when its isolation changes, like the real client.
type replacingDocker struct {
	*fakeDocker
	last *docker.IsolatedNetworkOptions
}

func (d *replacingDocker) EnsureIsolatedNetwork(ctx context.Context, name string, opts docker.IsolatedNetworkOptions) (string, bool, error) {
	id, _, err := d.fakeDocker.EnsureIsolatedNetwork(ctx, name, opts)
	replaced := d.last != nil && d.last.Internal != opts.Internal
	d.last = &opts
	return id, replaced, err
}

func switchHarness(t *testing.T, mode *string) *harness {
	t.Helper()
	h := newHarness(t)
	h.m.docker = &replacingDocker{fakeDocker: h.dk}
	h.m.cfg.EgressImage = "registry.example.com/levelrail:v1"
	h.m.pushFn = func(context.Context, string, egress.Policy) error { return nil }
	h.m.SetEgressModeSource(func() string { return *mode })
	return h
}

func pluginSpecs(h *harness) (n int, lastEnv map[string]string) {
	for _, s := range h.dk.specs {
		if s.Name == "ns-plugin-example" {
			n, lastEnv = n+1, s.Env
		}
	}
	return n, lastEnv
}

func TestEgressModeSwitchRestartsConnectedPlugin(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{EgressOpen, EgressProxy},
		{EgressProxy, EgressOpen},
	} {
		t.Run(tc.from+" to "+tc.to, func(t *testing.T) {
			ctx := context.Background()
			mode := tc.from
			h := switchHarness(t, &mode)
			man := bytes.Replace(manifestYAML("[read]"), []byte("outbound_hosts: []"), []byte("outbound_hosts: [hooks.example.com]"), 1)
			if _, err := h.m.Install(ctx, h.request(man), "admin"); err != nil {
				t.Fatal(err)
			}
			if _, err := h.m.Approve(ctx, "example", []string{AbilityRead}, "admin"); err != nil {
				t.Fatal(err)
			}
			if _, err := h.m.Enable(ctx, "example", "admin"); err != nil {
				t.Fatal(err)
			}
			h.m.Reconcile(ctx)
			before, _ := pluginSpecs(h)
			if before != 1 || !h.m.Running("example") {
				t.Fatalf("specs = %d, want one running plugin", before)
			}

			mode = tc.to
			h.m.Reconcile(ctx)
			n, env := pluginSpecs(h)
			if _, proxied := env["HTTPS_PROXY"]; n != 2 || proxied != (tc.to == EgressProxy) {
				t.Fatalf("specs = %d, proxied = %v", n, proxied)
			}
			// The network replacement must not orphan the instance being started.
			h.m.Reconcile(ctx)
			if n, _ := pluginSpecs(h); n != 2 || !h.m.Running("example") {
				t.Fatalf("specs = %d, want the restarted plugin to stay up", n)
			}
		})
	}
}

func TestCloudCallRefusedUntilPluginRestartedInProxyMode(t *testing.T) {
	ctx := context.Background()
	r := newCloudRig(t)
	in := r.h.m.inst("fakecloud")
	// A container from before the switch: the setting already reads proxy.
	in.mu.Lock()
	in.egressMode = EgressOpen
	in.mu.Unlock()
	if _, err := r.prov.ListRegions(ctx); !errors.Is(err, ErrCloudEgressRefused) {
		t.Fatalf("err = %v", err)
	}
	if len(r.fc.creds) != 0 || len(r.given) != 0 {
		t.Fatal("no credential may be read or sent before the restart")
	}
	r.h.m.Reconcile(ctx)
	if _, err := r.prov.ListRegions(ctx); err != nil {
		t.Fatalf("after restart: %v", err)
	}
}
