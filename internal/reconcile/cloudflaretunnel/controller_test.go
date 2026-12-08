package cloudflaretunnel

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// fakeStore is a hand-written fake, the same pattern
// internal/reconcile/database's own fakeStore establishes.
type fakeStore struct {
	settings store.CloudflareTunnelSettings
	err      error
}

func (f *fakeStore) GetCloudflareTunnelSettings(_ context.Context) (store.CloudflareTunnelSettings, error) {
	if f.err != nil {
		return store.CloudflareTunnelSettings{}, f.err
	}
	return f.settings, nil
}

// fakeTokens is a hand-written fake for TokenResolver.
type fakeTokens struct {
	value      string
	set        bool
	existsErr  error
	resolveErr error
}

func (f *fakeTokens) Exists(_ context.Context, _, _ string) (bool, error) {
	if f.existsErr != nil {
		return false, f.existsErr
	}
	return f.set, nil
}

func (f *fakeTokens) Resolve(_ context.Context, _, _ string) (string, error) {
	if f.resolveErr != nil {
		return "", f.resolveErr
	}
	if !f.set {
		return "", errors.New("not found")
	}
	return f.value, nil
}

// fakeRuntime is a stateful fake, the same pattern
// internal/reconcile/database's own fakeRuntime establishes, trimmed to
// what this controller actually calls (no volumes/networks).
type fakeRuntime struct {
	mu         sync.Mutex
	containers map[string]*docker.ContainerState
	nextID     int

	createErr error
	startErr  error
	stopErr   error
	removeErr error

	// notReady, logs and exit drive the health probes.
	notReady bool
	logs     string
	exit     *docker.ExitState

	createCalls    int
	removeCalls    int
	lastCreateSpec docker.ContainerSpec
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{containers: map[string]*docker.ContainerState{}}
}

// seed always seeds under "acme-cloudflared": every test that calls it
// also uses WithContainerPrefix("acme").
func (f *fakeRuntime) seed(image string, running bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	const name = "acme-cloudflared"
	f.containers[name] = &docker.ContainerState{ID: strconv.Itoa(f.nextID), Name: name, Image: image, Running: running,
		Networks: []docker.ContainerNetwork{{Name: NetworkName("acme")}},
		Labels:   (&Controller{tokens: &fakeTokens{}, prefix: "acme"}).desiredSpec(name, "tok").Labels}
}

func (f *fakeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cs, ok := f.containers[name]
	if !ok {
		return nil, nil
	}
	cp := *cs
	return &cp, nil
}

func (f *fakeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls++
	f.lastCreateSpec = spec
	if f.createErr != nil {
		return "", f.createErr
	}
	f.nextID++
	id := strconv.Itoa(f.nextID)
	cs := &docker.ContainerState{ID: id, Name: spec.Name, Image: spec.Image, Labels: spec.Labels}
	if spec.Network != nil {
		cs.Networks = []docker.ContainerNetwork{{Name: spec.Network.Name, IPAddress: "10.88.0.2"}}
	}
	f.containers[spec.Name] = cs
	return id, nil
}

func (f *fakeRuntime) Start(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	for _, cs := range f.containers {
		if cs.ID == id {
			cs.Running = true
		}
	}
	return nil
}

func (f *fakeRuntime) Stop(_ context.Context, id string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopErr != nil {
		return f.stopErr
	}
	for _, cs := range f.containers {
		if cs.ID == id {
			cs.Running = false
		}
	}
	return nil
}

func (f *fakeRuntime) UpdateResources(_ context.Context, _ string, _ docker.Resources) error {
	return nil
}

func (f *fakeRuntime) Remove(_ context.Context, id string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeCalls++
	if f.removeErr != nil {
		return f.removeErr
	}
	for name, cs := range f.containers {
		if cs.ID == id {
			delete(f.containers, name)
		}
	}
	return nil
}

func (f *fakeRuntime) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.containers)
}

func (f *fakeRuntime) ListByPrefix(_ context.Context, _ string) ([]docker.ContainerState, error) {
	return nil, nil
}

func (f *fakeRuntime) ListImages(_ context.Context, _ string) ([]docker.ImageInfo, error) {
	return nil, nil
}

func (f *fakeRuntime) Events(_ context.Context) (<-chan docker.Event, <-chan error) {
	return nil, nil
}

func (f *fakeRuntime) EnsureVolume(_ context.Context, _ string) error { return nil }

func (f *fakeRuntime) EnsureNetwork(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (f *fakeRuntime) RemoveNetwork(_ context.Context, _ string) error      { return nil }
func (f *fakeRuntime) NetworkConnect(context.Context, string, string) error { return nil }
func (f *fakeRuntime) NetworkDisconnect(context.Context, string, string, bool) error {
	return nil
}

func (f *fakeRuntime) ListNetworksByPrefix(_ context.Context, _ string) ([]docker.NetworkInfo, error) {
	return nil, nil
}

func (f *fakeRuntime) Exec(_ context.Context, _ string, _ []string) (io.ReadCloser, error) {
	if f.notReady {
		return nil, errors.New("not ready")
	}
	return io.NopCloser(strings.NewReader("")), nil
}

func (f *fakeRuntime) TailLogs(context.Context, string, int) (string, error) { return f.logs, nil }

func (f *fakeRuntime) InspectExitState(context.Context, string) (*docker.ExitState, error) {
	return f.exit, nil
}

func (f *fakeRuntime) ExecWithInput(_ context.Context, _ string, _ []string, _ io.Reader) (io.ReadCloser, error) {
	return nil, errors.New("fakeRuntime: ExecWithInput not implemented")
}

func (f *fakeRuntime) EnsureReservedNetwork(context.Context, string) (netip.Prefix, error) {
	return netip.MustParsePrefix("10.88.0.0/24"), nil
}

func conditionOf(t *testing.T, result reconcile.Result) reconcile.Condition {
	t.Helper()
	if len(result.Conditions) == 0 {
		t.Fatal("expected at least one condition, got none")
	}
	return result.Conditions[0]
}

func TestReconcile_DisabledNoToken_NoContainer(t *testing.T) {
	rt := newFakeRuntime()
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: false}}, &fakeTokens{}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.count() != 0 {
		t.Errorf("container count = %d, want 0", rt.count())
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "Disabled" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=Disabled", cond)
	}
}

func TestReconcile_EnabledNoToken_NoContainer_ReportsFalse(t *testing.T) {
	rt := newFakeRuntime()
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, &fakeTokens{}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.count() != 0 {
		t.Errorf("container count = %d, want 0", rt.count())
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "TokenNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=TokenNotConfigured", cond)
	}
}

func TestReconcile_EnabledWithToken_CreatesAndStartsContainer(t *testing.T) {
	rt := newFakeRuntime()
	tokens := &fakeTokens{value: "super-secret-token", set: true}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, tokens, rt, WithContainerPrefix("acme"))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
	state, _ := rt.InspectByName(context.Background(), "acme-cloudflared")
	if state == nil || !state.Running {
		t.Fatalf("container %+v, want a running acme-cloudflared container", state)
	}
	if rt.lastCreateSpec.Env[tunnelEnvKey] != "super-secret-token" {
		t.Errorf("TUNNEL_TOKEN env = %q, want the resolved token", rt.lastCreateSpec.Env[tunnelEnvKey])
	}
	if rt.lastCreateSpec.RestartPolicy != "unless-stopped" {
		t.Errorf("RestartPolicy = %q, want unless-stopped", rt.lastCreateSpec.RestartPolicy)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Connected" {
		t.Errorf("condition = %+v, want Status=True Reason=Connected", cond)
	}
}

func TestReconcile_AlreadyRunning_Idempotent_NoRecreate(t *testing.T) {
	rt := newFakeRuntime()
	tokens := &fakeTokens{value: "tok", set: true}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, tokens, rt, WithContainerPrefix("acme"))
	converge(t, c, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (already running, already-desired image)", rt.createCalls)
	}
	if rt.removeCalls != 0 {
		t.Errorf("removeCalls = %d, want 0", rt.removeCalls)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Connected" {
		t.Errorf("condition = %+v, want Status=True Reason=Connected", cond)
	}
}

func TestReconcile_Stopped_Restarts(t *testing.T) {
	rt := newFakeRuntime()
	tokens := &fakeTokens{value: "tok", set: true}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, tokens, rt, WithContainerPrefix("acme"))
	converge(t, c, rt)
	for _, cs := range rt.containers {
		cs.Running = false
	}

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (restart, not recreate)", rt.createCalls)
	}
	state, _ := rt.InspectByName(context.Background(), "acme-cloudflared")
	if state == nil || !state.Running {
		t.Fatalf("container %+v, want running after restart", state)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}
}

func TestReconcile_DisabledWhileRunning_RemovesContainer(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(defaultImage, true)
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: false}}, &fakeTokens{}, rt, WithContainerPrefix("acme"))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.count() != 0 {
		t.Errorf("container count = %d, want 0 after disabling", rt.count())
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "Disabled" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=Disabled", cond)
	}
}

func TestReconcile_NilTokenResolver_TreatedAsNoToken(t *testing.T) {
	rt := newFakeRuntime()
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, nil, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.count() != 0 {
		t.Errorf("container count = %d, want 0 with no secrets manager configured", rt.count())
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "TokenNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=TokenNotConfigured", cond)
	}
}

func TestReconcile_StoreError(t *testing.T) {
	rt := newFakeRuntime()
	c := New(&fakeStore{err: errors.New("db unreachable")}, &fakeTokens{}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StoreError" {
		t.Errorf("condition = %+v, want Status=False Reason=StoreError", cond)
	}
}

func TestReconcile_ImageChanged_ReplacesContainer(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed("cloudflare/cloudflared:2023.1.0", true)
	tokens := &fakeTokens{value: "tok", set: true}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, tokens, rt, WithContainerPrefix("acme"))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.removeCalls != 1 {
		t.Errorf("removeCalls = %d, want 1 (old image replaced)", rt.removeCalls)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
	state, _ := rt.InspectByName(context.Background(), "acme-cloudflared")
	if state == nil || state.Image != defaultImage {
		t.Fatalf("container %+v, want image = %q", state, defaultImage)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}
}

func TestReconcile_CreateFails_ReportsCreateFailed(t *testing.T) {
	rt := newFakeRuntime()
	rt.createErr = errors.New("no such image")
	tokens := &fakeTokens{value: "tok", set: true}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, tokens, rt, WithContainerPrefix("acme"))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CreateFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=CreateFailed", cond)
	}
}

// TestReconcile_CreateSucceedsStartFails_ReportsHalfSucceeded is the
// half-succeeded case the testing standard requires a test for: the
// container was created but never started. Reported under its own
// distinct reason so an operator can tell it apart from a clean create
// failure.
func TestReconcile_CreateSucceedsStartFails_ReportsHalfSucceeded(t *testing.T) {
	rt := newFakeRuntime()
	rt.startErr = errors.New("start failed")
	tokens := &fakeTokens{value: "tok", set: true}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, tokens, rt, WithContainerPrefix("acme"))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StartFailedAfterCreate" {
		t.Errorf("condition = %+v, want Status=False Reason=StartFailedAfterCreate", cond)
	}
}

func TestContainerName_DefaultsWhenPrefixEmpty(t *testing.T) {
	if got, want := ContainerName(""), "platform-cloudflared"; got != want {
		t.Errorf("ContainerName(\"\") = %q, want %q", got, want)
	}
	if got, want := ContainerName("Levelrail"), "Levelrail-cloudflared"; got != want {
		t.Errorf("ContainerName(%q) = %q, want %q", "Levelrail", got, want)
	}
}

func TestImageRef_EnvOverridesPinnedDefault(t *testing.T) {
	if got := imageRef(); got != defaultImage {
		t.Errorf("imageRef() = %q, want pinned default %q", got, defaultImage)
	}
	t.Setenv(imageEnv, "registry.example.com/cloudflared:custom")
	if got := imageRef(); got != "registry.example.com/cloudflared:custom" {
		t.Errorf("imageRef() = %q, want env override", got)
	}
}

// converge creates the container once and resets the call counters.
func converge(t *testing.T, c *Controller, rt *fakeRuntime) {
	t.Helper()
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("initial Reconcile() error = %v", err)
	}
	rt.createCalls, rt.removeCalls = 0, 0
}

func TestReconcile_TokenRotated_Recreates(t *testing.T) {
	rt := newFakeRuntime()
	tokens := &fakeTokens{value: "first-token", set: true}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, tokens, rt, WithContainerPrefix("acme"))
	converge(t, c, rt)

	tokens.value = "second-token"
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.removeCalls != 1 || rt.createCalls != 1 || rt.lastCreateSpec.Env[tunnelEnvKey] != "second-token" {
		t.Fatalf("remove=%d create=%d, want one recreate with the new token", rt.removeCalls, rt.createCalls)
	}
	for k, v := range rt.lastCreateSpec.Labels {
		if strings.Contains(v, "second-token") {
			t.Errorf("label %q carries the token", k)
		}
	}
}

func TestReconcile_ForeignContainer_NeverTouched(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		for _, labels := range []map[string]string{nil, {appspec.InstanceLabelKey: "other", roleLabelKey: roleLabelValue}} {
			rt := newFakeRuntime()
			rt.seed(defaultImage, true)
			rt.containers["acme-cloudflared"].Labels = labels
			c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: enabled}}, &fakeTokens{value: "tok", set: true}, rt,
				WithContainerPrefix("acme"), WithInstanceID("mine"))
			result, err := c.Reconcile(context.Background())
			if err != nil || rt.removeCalls != 0 || rt.createCalls != 0 {
				t.Fatalf("enabled=%v: err=%v remove=%d create=%d", enabled, err, rt.removeCalls, rt.createCalls)
			}
			if enabled && conditionOf(t, result).Reason != "NameConflict" {
				t.Errorf("reason = %q, want NameConflict", conditionOf(t, result).Reason)
			}
		}
	}
}

func TestReconcile_LegacyContainer_IsAdoptedByReplacing(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(defaultImage, true)
	rt.containers["acme-cloudflared"].Labels = map[string]string{appspec.InstanceLabelKey: "mine"}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, &fakeTokens{value: "tok", set: true}, rt,
		WithContainerPrefix("acme"), WithInstanceID("mine"))
	if _, err := c.Reconcile(context.Background()); err != nil || rt.removeCalls != 1 || rt.createCalls != 1 {
		t.Fatalf("err=%v remove=%d create=%d, want one replace", err, rt.removeCalls, rt.createCalls)
	}
}

func TestReconcile_HealthStates(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	tests := []struct {
		name   string
		logs   string
		exit   *docker.ExitState
		status reconcile.ConditionStatus
		reason string
	}{
		{"starting", "", &docker.ExitState{Running: true, StartedAt: time.Now()}, reconcile.ConditionUnknown, ReasonConnecting},
		{"never connects", "", &docker.ExitState{Running: true, StartedAt: old}, reconcile.ConditionFalse, "NotConnected"},
		{"bad token", "Provided Tunnel token is not valid.", nil, reconcile.ConditionFalse, "BadToken"},
		{"crash loop", "", &docker.ExitState{Running: true, RestartCount: 9, ExitCode: 1, StartedAt: time.Now()}, reconcile.ConditionFalse, "CrashLooping"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rejectedTokens.Clear()
			rt := newFakeRuntime()
			rt.notReady, rt.logs, rt.exit = true, tt.logs, tt.exit
			c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}}, &fakeTokens{value: "tok", set: true}, rt, WithContainerPrefix("acme"))
			result, err := c.Reconcile(context.Background())
			if err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			if cond := conditionOf(t, result); cond.Status != tt.status || cond.Reason != tt.reason {
				t.Errorf("condition = %+v, want %s %s", cond, tt.status, tt.reason)
			}
		})
	}
}
