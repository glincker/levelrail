package tailscale

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	testKey     = "tskey-auth-kTEST-hiddenpart"
	runningJSON = `{"BackendState":"Running","TailscaleIPs":["100.64.0.9"],"Self":{"DNSName":"box.t.ts.net.","CapMap":{}},"CertDomains":["box.t.ts.net"]}`
)

type fakeStore struct {
	settings store.TailscaleSettings
	serves   []store.TailscaleServe
	apps     map[string]*store.DesiredService
}

func (f *fakeStore) GetTailscaleSettings(context.Context) (store.TailscaleSettings, error) {
	return f.settings, nil
}
func (f *fakeStore) ListTailscaleServes(context.Context) ([]store.TailscaleServe, error) {
	return slices.Clone(f.serves), nil
}
func (f *fakeStore) DeleteTailscaleServe(_ context.Context, app string) error {
	f.serves = slices.DeleteFunc(f.serves, func(s store.TailscaleServe) bool { return s.App == app })
	return nil
}
func (f *fakeStore) FinishTailscaleCleanup(context.Context) error {
	f.settings.Cleanup = false
	return nil
}
func (f *fakeStore) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	if s := f.apps[name]; s != nil {
		return s, nil
	}
	return nil, store.ErrServiceNotFound
}

type fakeKeys struct{ key string }

func (f fakeKeys) Exists(context.Context, string, string) (bool, error)    { return f.key != "", nil }
func (f fakeKeys) Resolve(context.Context, string, string) (string, error) { return f.key, nil }

// fakeRuntime implements only what the controller calls; anything else panics.
type fakeRuntime struct {
	docker.Runtime
	state      *docker.ContainerState
	spec       docker.ContainerSpec
	status     string
	logs       string
	serve      string
	probe      string
	calls      []string
	setServes  int
	restarts   int
	startedAgo time.Duration
	labels     map[string]string // of the network
	volume     docker.VolumeOwner
	hangServe  bool
}

func (f *fakeRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	if f.state == nil {
		return nil, nil
	}
	s := *f.state
	s.Networks = slices.Clone(s.Networks)
	return &s, nil
}
func (f *fakeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.spec = spec
	f.state = &docker.ContainerState{ID: "c1", Name: spec.Name, Image: spec.Image, Labels: spec.Labels, Networks: []docker.ContainerNetwork{{Name: spec.Network.Name}}}
	f.calls = append(f.calls, "create")
	return "c1", nil
}
func (f *fakeRuntime) Start(context.Context, string) error                   { f.state.Running = true; return nil }
func (f *fakeRuntime) Stop(context.Context, string, time.Duration) error     { return nil }
func (f *fakeRuntime) EnsureNetwork(context.Context, string) (string, error) { return "n", nil }
func (f *fakeRuntime) EnsureVolume(context.Context, string) error            { return nil }
func (f *fakeRuntime) EnsureLabeledNetwork(_ context.Context, _ string, l map[string]string) (string, error) {
	f.labels = l
	return "n", nil
}
func (f *fakeRuntime) ListNetworksByPrefix(_ context.Context, name string) ([]docker.NetworkInfo, error) {
	return []docker.NetworkInfo{{Name: name + "-other", Labels: f.labels}, {Name: name, Labels: f.labels}}, nil
}
func (f *fakeRuntime) EnsureOwnedVolume(_ context.Context, _ string, o docker.VolumeOwner) error {
	f.volume = o
	return nil
}
func (f *fakeRuntime) VolumeOwnedBy(_ context.Context, _ string, o docker.VolumeOwner) (bool, error) {
	return f.volume == o, nil
}
func (f *fakeRuntime) TailLogs(context.Context, string, int) (string, error) { return f.logs, nil }
func (f *fakeRuntime) Remove(context.Context, string, bool) error {
	f.state = nil
	f.calls = append(f.calls, "remove")
	return nil
}
func (f *fakeRuntime) RemoveNetwork(_ context.Context, n string) error {
	f.calls = append(f.calls, "rmnet "+n)
	return nil
}
func (f *fakeRuntime) RemoveVolume(_ context.Context, n string) error {
	f.calls = append(f.calls, "rmvol "+n)
	return nil
}
func (f *fakeRuntime) NetworkConnect(_ context.Context, n, _ string) error {
	f.state.Networks = append(f.state.Networks, docker.ContainerNetwork{Name: n})
	return nil
}
func (f *fakeRuntime) NetworkDisconnect(_ context.Context, n, _ string, _ bool) error {
	f.state.Networks = slices.DeleteFunc(f.state.Networks, func(x docker.ContainerNetwork) bool { return x.Name == n })
	return nil
}
func (f *fakeRuntime) InspectExitState(context.Context, string) (*docker.ExitState, error) {
	return &docker.ExitState{Running: true, RestartCount: f.restarts, StartedAt: time.Now().Add(-f.startedAgo)}, nil
}
func (f *fakeRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	out := f.status
	switch {
	case cmd[0] == "sh":
		out = f.probe
	case cmd[1] == "serve":
		out = f.serve
	case cmd[1] == "logout":
		f.calls, out = append(f.calls, "logout"), ""
	}
	return io.NopCloser(strings.NewReader(out)), nil
}
func (f *fakeRuntime) ExecWithInput(_ context.Context, _ string, _ []string, in io.Reader) (io.ReadCloser, error) {
	if f.hangServe {
		r, _ := io.Pipe()
		return r, nil
	}
	raw, _ := io.ReadAll(in)
	f.serve = string(raw)
	f.setServes++
	return io.NopCloser(strings.NewReader("")), nil
}

func newTest(st *fakeStore, rt *fakeRuntime, key string) *Controller {
	return New(st, fakeKeys{key}, rt, WithContainerPrefix("lr"), WithInstanceID("i1"), WithDashboardOrigin("http://host.docker.internal:8080"),
		WithAppTarget(func(s *store.DesiredService) AppTarget { return AppTarget{Network: "lr-app-" + s.AppID, Alias: "web"} }))
}

func pass(t *testing.T, c *Controller) reconcile.Condition {
	t.Helper()
	res, err := c.Reconcile(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return res.Conditions[0]
}

func TestReconcileServesTargetsAndConverges(t *testing.T) {
	st := &fakeStore{
		settings: store.TailscaleSettings{Enabled: true, Hostname: "box"},
		serves:   []store.TailscaleServe{{Port: 443}, {App: "shop-web", Port: 8443, Funnel: true}, {App: "deleted", Port: 10000, Funnel: true}},
		apps:     map[string]*store.DesiredService{"shop-web": {Name: "shop-web", AppID: "shop", Port: 3000}},
	}
	rt := &fakeRuntime{status: runningJSON, serve: "{}", probe: "open"}
	c := newTest(st, rt, testKey)

	// The tailnet grants no Funnel, so the address must stay private and say why.
	if got := pass(t, c); got.Reason != ReasonFunnelNotAllowed {
		t.Fatalf("condition = %+v", got)
	}
	if strings.Contains(rt.serve, "AllowFunnel") || !strings.Contains(rt.serve, "http://web.lr-app-shop:3000") || strings.Contains(rt.serve, "10000") {
		t.Errorf("serve config = %s", rt.serve)
	}
	if len(st.serves) != 2 {
		t.Errorf("a deleted app must lose its row: %+v", st.serves)
	}
	if rt.spec.Env["TS_USERSPACE"] != "true" || rt.spec.NetworkMode == "host" {
		t.Error("the node must not share the host network")
	}
	for k, v := range rt.spec.Labels {
		if strings.Contains(v, "hiddenpart") {
			t.Errorf("label %s carries the key", k)
		}
	}

	rt.status = strings.Replace(runningJSON, `"CapMap":{}`, `"CapMap":{"funnel":null}`, 1)
	if got := pass(t, c); got.Status != reconcile.ConditionTrue || !strings.Contains(rt.serve, `"AllowFunnel":{"box.t.ts.net:8443":true}`) {
		t.Fatalf("condition = %+v, serve = %s", got, rt.serve)
	}
	writes := rt.setServes
	pass(t, c)
	if rt.setServes != writes || slices.Contains(rt.calls, "remove") {
		t.Error("a settled node must not be written to or replaced")
	}

	st.serves = nil
	pass(t, c)
	if rt.serve != "{}" || len(rt.state.Networks) != 1 {
		t.Errorf("unserved: serve = %s, networks = %v", rt.serve, rt.state.Networks)
	}
}

func TestReconcileDisconnectRemovesOnlyWhatIsOurs(t *testing.T) {
	st := &fakeStore{settings: store.TailscaleSettings{Enabled: true}}
	rt := &fakeRuntime{status: runningJSON, serve: "{}"}
	pass(t, newTest(st, rt, testKey))

	// Paused with the key kept: the device identity must survive.
	st.settings = store.TailscaleSettings{}
	rt.calls = nil
	pass(t, newTest(st, rt, testKey))
	if !slices.Equal(rt.calls, []string{"remove"}) {
		t.Errorf("pause calls = %v", rt.calls)
	}

	st.settings.Enabled = true
	pass(t, newTest(st, rt, testKey))
	st.settings = store.TailscaleSettings{Cleanup: true}
	rt.calls = nil
	pass(t, newTest(st, rt, ""))
	if want := []string{"logout", "remove", "rmvol lr-tailscale-state", "rmnet lr-tailscale-edge"}; !slices.Equal(rt.calls, want) || st.settings.Cleanup {
		t.Errorf("disconnect calls = %v, want %v", rt.calls, want)
	}

	// Same names, but another instance made them.
	rt.labels = map[string]string{roleLabelKey: ControllerName, appspec.InstanceLabelKey: "i2"}
	rt.volume = docker.VolumeOwner{}
	st.settings, rt.calls = store.TailscaleSettings{Cleanup: true}, nil
	pass(t, newTest(st, rt, ""))
	if len(rt.calls) != 0 || st.settings.Cleanup {
		t.Errorf("another instance's volume or network was touched: %v", rt.calls)
	}

	rt.state = &docker.ContainerState{ID: "x", Name: "lr-tailscale", Running: true}
	st.settings, rt.calls = store.TailscaleSettings{Cleanup: true}, nil
	pass(t, newTest(st, rt, ""))
	if len(rt.calls) != 0 || rt.state == nil {
		t.Errorf("someone else's container was touched: %v", rt.calls)
	}
	st.settings.Enabled = true
	if got := pass(t, newTest(st, rt, testKey)); got.Reason != "NameConflict" {
		t.Errorf("condition = %+v", got)
	}
}

func TestReconcileSurvivesAHungServeCommand(t *testing.T) {
	t.Setenv(checkTimeoutEnv, "50ms")
	st := &fakeStore{settings: store.TailscaleSettings{Enabled: true}, serves: []store.TailscaleServe{{Port: 443}}}
	c := newTest(st, &fakeRuntime{status: runningJSON, serve: "{}", probe: "open", hangServe: true}, testKey)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = c.Reconcile(context.Background())
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a hung serve command blocks the reconcile worker")
	}
}

func TestReconcileExplainsWhyItIsNotConnected(t *testing.T) {
	const needsLogin = `{"BackendState":"NeedsLogin"}`
	for name, tc := range map[string]struct {
		status, logs, probe string
		ago                 time.Duration
		want                string
	}{
		"starting":       {needsLogin, "", "", time.Second, ReasonConnecting},
		"refused key":    {needsLogin, "boot: failed to auth tailscale: exit 1 invalid key", "", time.Second, ReasonBadKey},
		"key expired":    {needsLogin, "", "", time.Hour, ReasonNeedsLogin},
		"needs approval": {`{"BackendState":"NeedsMachineAuth"}`, "", "", time.Hour, ReasonNeedsApproval},
		"no https":       {strings.Replace(runningJSON, `["box.t.ts.net"]`, `[]`, 1), "", "open", time.Hour, ReasonHTTPSDisabled},
		"firewall":       {runningJSON, "", "blocked", time.Hour, ReasonOriginBlocked},
	} {
		t.Run(name, func(t *testing.T) {
			probes.Clear()
			st := &fakeStore{settings: store.TailscaleSettings{Enabled: true}, serves: []store.TailscaleServe{{Port: 443}}}
			rt := &fakeRuntime{status: tc.status, logs: tc.logs, probe: tc.probe, startedAgo: tc.ago, serve: "{}"}
			pass(t, newTest(st, rt, testKey))
			got := pass(t, newTest(st, rt, testKey))
			if got.Reason != tc.want || strings.Contains(got.Message, "hiddenpart") {
				t.Errorf("condition = %+v, want %s", got, tc.want)
			}
		})
	}
}
