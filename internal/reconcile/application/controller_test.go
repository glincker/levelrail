package application

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// fakeStore is a hand-written fake, not a mocking framework, the same
// pattern nginxdemo's tests already established for docker.Runtime.
type fakeStore struct {
	svc        *store.DesiredService
	err        error
	streams    []store.AppStream
	streamsErr error
	// afterFirst, when set, replaces svc once the first read returned,
	// standing in for a deploy that lands while a pass is in flight.
	afterFirst *store.DesiredService
}

func (f *fakeStore) GetDesiredService(_ context.Context, _ string) (*store.DesiredService, error) {
	if f.err != nil {
		return nil, f.err
	}
	svc := f.svc
	if f.afterFirst != nil {
		f.svc, f.afterFirst = f.afterFirst, nil
	}
	return svc, nil
}

func (f *fakeStore) ListAppStreamsForService(_ context.Context, _ string) ([]store.AppStream, error) {
	if f.streamsErr != nil {
		return nil, f.streamsErr
	}
	return f.streams, nil
}

// fakeRuntime is a stateful fake, not just a call counter: it tracks an
// in-memory set of "containers" so multi-step scenarios (create, then
// probe, then clean up something else) can be tested realistically,
// exactly the kind of scenario this controller's logic actually has.
// Every created container's Ports point at hostPort, standing in for one
// real backend (usually an httptest.Server) every test wires up.
type fakeRuntime struct {
	mu         sync.Mutex
	containers map[string]*docker.ContainerState
	listCalls  int // ListByPrefix invocations
	// exitStates backs InspectExitState (docker.ExitStateInspector),
	// keyed by container name; absent means "no exit info recorded yet,"
	// distinct from a zero-value *docker.ExitState. crashContainer sets
	// this to simulate an OOM-killed or otherwise-exited container mid
	// readiness wait.
	exitStates     map[string]*docker.ExitState
	inspectExitErr error // when set, InspectExitState fails with it
	nextID         int
	hostPort       int

	// trackPorts makes Start publish the spec's host ports and fail with
	// Docker's "port is already allocated" while another running container
	// holds the same host port. specPorts remembers each created container's
	// requested bindings by ID.
	trackPorts bool
	// overlapStarts counts Starts that found another container running.
	overlapStarts int
	specPorts     map[string][]docker.PortBinding
	// startNoPortsOnce makes the next Start succeed without publishing
	// any port, the Docker quirk after a failed first start.
	startNoPortsOnce bool

	createErr error
	startErr  error
	stopErr   error
	// stopErrOnCall fails exactly the Nth (1-based) Stop call.
	stopErrOnCall int
	removeErr     error
	inspectErr    error
	// inspectErrOnCall fails exactly the Nth (1-based) InspectByName
	// call and no other, so a test can break the one inspect a specific
	// step makes (the liveness check's own, say) without breaking the
	// earlier inspects that step depends on having succeeded.
	inspectErrOnCall   int
	inspectCalls       int
	ensureVolumeErr    error
	updateResourcesErr error
	// startErrOnce fails exactly the next Start call, then clears
	// itself: the "broken container, but recreating it works" scenario,
	// distinct from startErr's "every Start fails" shape.
	startErrOnce error
	// createErrOnCall fails exactly the Nth (1-based) Create call, for
	// mid-rollout failures (the second replica of a rolling deploy).
	createErrOnCall error
	createErrCallNo int

	createCalls          int
	removeCalls          int
	stopCalls            int
	startCalls           int
	updateResourcesCalls int
	ensureVolumeCalls    []string
	lastCreateEnv        map[string]string
	// lastCreateSpec is the full spec passed to the most recent Create
	// call, for assertions (like the mesh DNS wiring tests) that need
	// more than just Env.
	lastCreateSpec docker.ContainerSpec
	// lastUpdateResourcesID/lastUpdateResources record the most recent
	// UpdateResources call's arguments, for tests asserting a
	// resource-only diff converges via a live update rather than a
	// recreate.
	lastUpdateResourcesID string
	lastUpdateResources   docker.Resources

	// networks, ensureNetworkCalls, ensureNetworkErr, removeNetworkErr,
	// and callOrder back the per-app networking and rolling-deploy
	// tests: networks tracks which names EnsureNetwork has (idempotently)
	// created, callOrder records "network:<name>", "create:<name>", and
	// "remove:<name>" in the order this fake actually saw them so a test
	// can assert e.g. the network exists before the container that needs
	// it does, or that a rolling deploy creates a replacement before
	// removing the replica it's retiring.
	networks           map[string]string
	ensureNetworkCalls int
	ensureNetworkErr   error
	removeNetworkErr   error
	removedNetworks    []string
	callOrder          []string
	// connections tracks NetworkConnect calls as "<network>:<containerID>"
	// strings, for the database-network-bridging tests to assert against
	// without needing a full map[string][]string shape.
	connections       []string
	networkConnectErr error
	// networkLabels, keyed the same as networks, backs
	// ListNetworksByPrefix's own NetworkInfo.Labels: absent means no
	// labels at all (a network this fake never explicitly labeled), the
	// same "unlabeled, not foreign" default the real Client's own
	// unconfigured case has.
	networkLabels map[string]map[string]string

	// execErr, when set, makes Exec itself fail (a transport-level
	// failure, e.g. the exec session never started), distinct from
	// execExitCode below which simulates the command running to
	// completion and exiting nonzero.
	execErr      error
	execExitCode int
	execOutput   string
	execStderr   string
	execCalls    []execCallRecord
	// execFailCount, when > 0, makes exactly that many subsequent Exec
	// calls return a nonzero exit (decrementing itself each time), then
	// Exec reverts to its normal execExitCode/execOutput behavior: the
	// "sidecar running but its boot script hasn't finished installing
	// rules yet" case egress readiness polling is meant to tolerate and
	// eventually clear, distinct from execExitCode's permanent-failure
	// shape.
	execFailCount int
}

// execCallRecord is one Exec call fakeRuntime observed, for assertions
// that need to know exactly what command ran and against which
// container, the same "stateful fake, not just a call counter" reasoning
// this type's own doc comment already gives for containers.
type execCallRecord struct {
	containerID string
	cmd         []string
}

// execExitReader simulates docker.Runtime.Exec's real contract: cmd's
// output is delivered by ordinary Reads, and (if err is non-nil) a
// trailing error, typically a *docker.ExecExitError, is returned once
// that output is exhausted rather than up front, exactly as
// streamExecOutput's own doc comment (internal/docker/client.go)
// documents for the real implementation.
type execExitReader struct {
	r   *strings.Reader
	err error
}

func (e *execExitReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err == io.EOF && e.err != nil {
		return n, e.err
	}
	return n, err
}

func (e *execExitReader) Close() error { return nil }

func newFakeRuntime(hostPort int) *fakeRuntime {
	return &fakeRuntime{
		containers: map[string]*docker.ContainerState{}, exitStates: map[string]*docker.ExitState{},
		networks: map[string]string{}, networkLabels: map[string]map[string]string{}, hostPort: hostPort,
	}
}

// crashContainer simulates a container dying mid readiness-wait: it
// flips the container's own Running state (so a subsequent
// InspectByName also reflects it, matching what waitReady's OOM-kill
// fast path expects to observe) and records the exit reason
// InspectExitState reports.
func (f *fakeRuntime) crashContainer(name string, oomKilled bool, exitCode int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cs, ok := f.containers[name]; ok {
		cs.Running = false
	}
	f.exitStates[name] = &docker.ExitState{Running: false, OOMKilled: oomKilled, ExitCode: exitCode}
}

// setExitState records what InspectExitState reports for name without
// touching the container's own Running flag, the divergence
// crashContainer deliberately keeps in lockstep: Docker's container list
// can still show a container a real inspect already knows has exited.
func (f *fakeRuntime) setExitState(name string, es *docker.ExitState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exitStates[name] = es
}

// InspectExitState implements docker.ExitStateInspector, unconditionally
// (not opt-in): every existing waitReady-driven test now also exercises
// watchForCrash's "still running, keep waiting" path harmlessly, proving
// its presence alone doesn't change behavior for a container that never
// crashes, on top of the tests that call crashContainer to prove the
// fast-fail path itself.
func (f *fakeRuntime) InspectExitState(_ context.Context, name string) (*docker.ExitState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.inspectExitErr != nil {
		return nil, f.inspectExitErr
	}
	es, ok := f.exitStates[name]
	if !ok {
		return nil, nil
	}
	cp := *es
	return &cp, nil
}

func (f *fakeRuntime) seed(name string, running bool) {
	f.seedLabeled(name, running, nil)
}

// seedLabeled is seed plus labels, for tests asserting the
// instance-ownership check staleContainers/ownsInstance applies on top
// of the existing name-based one.
func (f *fakeRuntime) seedLabeled(name string, running bool, labels map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	cs := &docker.ContainerState{ID: strconv.Itoa(f.nextID), Name: name, Running: running, Labels: labels}
	if running && f.hostPort != 0 {
		cs.Ports = []docker.PortBinding{{ContainerPort: 80, HostPort: f.hostPort}}
	}
	f.containers[name] = cs
}

func (f *fakeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspectCalls++
	if f.inspectErr != nil {
		return nil, f.inspectErr
	}
	if f.inspectErrOnCall != 0 && f.inspectCalls == f.inspectErrOnCall {
		return nil, errors.New("docker daemon unavailable")
	}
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
	f.lastCreateEnv = spec.Env
	f.lastCreateSpec = spec
	f.callOrder = append(f.callOrder, "create:"+spec.Name)
	if f.createErrCallNo != 0 && f.createCalls == f.createErrCallNo {
		return "", f.createErrOnCall
	}
	if f.createErr != nil {
		return "", f.createErr
	}
	f.nextID++
	id := strconv.Itoa(f.nextID)
	f.containers[spec.Name] = &docker.ContainerState{ID: id, Name: spec.Name, Image: spec.Image, Labels: spec.Labels}
	if f.trackPorts {
		if f.specPorts == nil {
			f.specPorts = map[string][]docker.PortBinding{}
		}
		f.specPorts[id] = spec.Ports
	}
	if len(spec.Ports) > 0 {
		f.containers[spec.Name].ConfiguredPorts = spec.Ports
	}
	return id, nil
}

func (f *fakeRuntime) Start(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCalls++
	for _, other := range f.containers {
		if other.ID != id && other.Running {
			f.overlapStarts++
			break
		}
	}
	if f.startErr != nil {
		return f.startErr
	}
	if f.startErrOnce != nil {
		err := f.startErrOnce
		f.startErrOnce = nil
		return err
	}
	if f.trackPorts {
		for _, want := range f.specPorts[id] {
			for _, other := range f.containers {
				if other.ID == id || !other.Running {
					continue
				}
				for _, held := range other.Ports {
					if want.HostPort != 0 && held.HostPort == want.HostPort {
						return errors.New("Bind for 0.0.0.0:" + strconv.Itoa(want.HostPort) + " failed: port is already allocated")
					}
				}
			}
		}
	}
	for _, cs := range f.containers {
		if cs.ID == id {
			cs.Running = true
			if f.trackPorts {
				if f.startNoPortsOnce {
					f.startNoPortsOnce = false
				} else {
					cs.Ports = f.specPorts[id]
				}
				continue
			}
			if f.hostPort != 0 {
				cs.Ports = []docker.PortBinding{{ContainerPort: fakeRoutedPort(cs), HostPort: f.hostPort}}
			}
		}
	}
	return nil
}

// fakeRoutedPort is the container port the created spec routes, 80 by default.
func fakeRoutedPort(cs *docker.ContainerState) int {
	if len(cs.ConfiguredPorts) > 0 && cs.ConfiguredPorts[0].ContainerPort != 0 {
		return cs.ConfiguredPorts[0].ContainerPort
	}
	return 80
}

func (f *fakeRuntime) Stop(_ context.Context, id string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls++
	if f.stopErrOnCall != 0 && f.stopCalls == f.stopErrOnCall {
		return errors.New("stop failed")
	}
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

func (f *fakeRuntime) UpdateResources(_ context.Context, id string, resources docker.Resources) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateResourcesCalls++
	f.lastUpdateResourcesID = id
	f.lastUpdateResources = resources
	if f.updateResourcesErr != nil {
		return f.updateResourcesErr
	}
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
			f.callOrder = append(f.callOrder, "remove:"+name)
		}
	}
	return nil
}

func (f *fakeRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	var out []docker.ContainerState
	for name, cs := range f.containers {
		if strings.HasPrefix(name, prefix) {
			out = append(out, *cs)
		}
	}
	return out, nil
}

func (f *fakeRuntime) ListImages(_ context.Context, _ string) ([]docker.ImageInfo, error) {
	return nil, nil
}

func (f *fakeRuntime) EnsureVolume(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureVolumeCalls = append(f.ensureVolumeCalls, name)
	return f.ensureVolumeErr
}

// EnsureNetwork is stateful, unlike EnsureVolume above: this package's
// own networking tests need to assert idempotency (calling it twice for
// the same name must not create it twice) and ordering (a network
// exists before the container that needs it is created), which a plain
// no-op can't exercise.
func (f *fakeRuntime) EnsureNetwork(_ context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureNetworkCalls++
	if f.ensureNetworkErr != nil {
		return "", f.ensureNetworkErr
	}
	if id, ok := f.networks[name]; ok {
		return id, nil
	}
	f.callOrder = append(f.callOrder, "network:"+name)
	id := "net-" + name
	f.networks[name] = id
	return id, nil
}

func (f *fakeRuntime) RemoveNetwork(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.removeNetworkErr != nil {
		return f.removeNetworkErr
	}
	delete(f.networks, name)
	f.removedNetworks = append(f.removedNetworks, name)
	return nil
}

func (f *fakeRuntime) NetworkConnect(_ context.Context, network, containerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.networkConnectErr != nil {
		return f.networkConnectErr
	}
	f.connections = append(f.connections, network+":"+containerID)
	return nil
}

func (f *fakeRuntime) NetworkDisconnect(_ context.Context, network, containerID string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	want := network + ":" + containerID
	for i, c := range f.connections {
		if c == want {
			f.connections = append(f.connections[:i], f.connections[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeRuntime) ListNetworksByPrefix(_ context.Context, prefix string) ([]docker.NetworkInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.NetworkInfo
	for name, id := range f.networks {
		if strings.HasPrefix(name, prefix) {
			out = append(out, docker.NetworkInfo{ID: id, Name: name, Labels: f.networkLabels[name]})
		}
	}
	return out, nil
}

func (f *fakeRuntime) Events(_ context.Context) (<-chan docker.Event, <-chan error) {
	return nil, nil
}

// Exec simulates this controller's own pre/post-deploy hook execution
// (runHook): execErr fails the exec session itself (a transport-level
// failure); otherwise execExitCode 0 means the command succeeded
// (execOutput is its stdout), and a nonzero execExitCode simulates the
// command running to completion and exiting nonzero, surfaced as a
// trailing *docker.ExecExitError the same way the real implementation
// does (execExitReader's own doc comment).
func (f *fakeRuntime) Exec(_ context.Context, containerID string, cmd []string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execCalls = append(f.execCalls, execCallRecord{containerID: containerID, cmd: cmd})
	if f.execErr != nil {
		return nil, f.execErr
	}
	if f.execFailCount > 0 {
		f.execFailCount--
		return &execExitReader{r: strings.NewReader(""), err: &docker.ExecExitError{ExitCode: 1}}, nil
	}
	var trailing error
	if f.execExitCode != 0 {
		trailing = &docker.ExecExitError{ExitCode: f.execExitCode, Stderr: f.execStderr}
	}
	return &execExitReader{r: strings.NewReader(f.execOutput), err: trailing}, nil
}

// ExecWithInput is the same no-op stub as Exec above, for the same
// reason: internal/backup's Restorer is the real caller, exercised by
// that package's own tests.
func (f *fakeRuntime) ExecWithInput(_ context.Context, _ string, _ []string, _ io.Reader) (io.ReadCloser, error) {
	return nil, errors.New("fakeRuntime: ExecWithInput not implemented")
}

func (f *fakeRuntime) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.containers)
}

func (f *fakeRuntime) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for name := range f.containers {
		out = append(out, name)
	}
	return out
}

func alwaysHealthy() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func neverHealthy() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
}

// healthyAfter simulates a slow cold start: unhealthy until d has elapsed
// since the server started, healthy from then on.
func healthyAfter(d time.Duration) *httptest.Server {
	start := time.Now()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if time.Since(start) < d {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
}

func serverPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse test server port: %v", err)
	}
	return port
}

func conditionOf(t *testing.T, result reconcile.Result) reconcile.Condition {
	t.Helper()
	if len(result.Conditions) == 0 {
		t.Fatal("expected at least one condition, got none")
	}
	return result.Conditions[0]
}

func TestController_Reconcile_NoDesiredState(t *testing.T) {
	rt := newFakeRuntime(0)
	c := New("web", &fakeStore{err: store.ErrServiceNotFound}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil (missing desired state is not a failure)", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "NoDesiredState" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=NoDesiredState", cond)
	}
}

func TestController_Reconcile_StoreError(t *testing.T) {
	rt := newFakeRuntime(0)
	c := New("web", &fakeStore{err: errors.New("db unreachable")}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StoreError" {
		t.Errorf("condition = %+v, want Status=False Reason=StoreError", cond)
	}
}

func TestController_Reconcile_FreshDeploy_NoHealthCheck(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
}

// TestController_Reconcile_Resources_ReachesContainerSpec mirrors
// internal/reconcile/database's own test of the same name: desired.Resources
// converts into ContainerSpec.Resources field-for-field, including the
// swap/cpuset fields alongside the existing memory/cpu ones.
func TestController_Reconcile_Resources_ReachesContainerSpec(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Resources: &store.ServiceResources{
			MemoryBytes:     512 * 1024 * 1024,
			NanoCPUs:        500_000_000,
			SwapMemoryBytes: 1024 * 1024 * 1024,
			CPUSetCPUs:      "0-1",
		},
	}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	want := &docker.Resources{
		MemoryBytes:     512 * 1024 * 1024,
		NanoCPUs:        500_000_000,
		SwapMemoryBytes: 1024 * 1024 * 1024,
		CPUSetCPUs:      "0-1",
	}
	if got := rt.lastCreateSpec.Resources; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Resources = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_AppStreams_ReachesContainerSpec confirms a
// raw TCP stream (store.AppStream) adds one extra docker.PortBinding to
// the created container's spec, alongside the service's own main port,
// publishing the stream's ContainerPort to an ephemeral loopback host
// port (never HostPort itself, which is what Caddy's own layer4
// listener binds; see streamPortBindings's doc comment).
func TestController_Reconcile_AppStreams_ReachesContainerSpec(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "pg", Image: "postgres:16", Port: 5432}
	c := New("pg", &fakeStore{svc: desired, streams: []store.AppStream{
		{ID: "stream_a", ServiceName: "pg", ContainerPort: 5433, HostPort: 15432, Protocol: store.AppStreamProtocolTCP},
	}}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	got := rt.lastCreateSpec.Ports
	want := []docker.PortBinding{
		{ContainerPort: 5432, HostIP: "127.0.0.1"},
		{ContainerPort: 5433, HostIP: "127.0.0.1", Protocol: store.AppStreamProtocolTCP},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// A stream on the routed port must not add a second ephemeral loopback
// binding for it: Docker could assign both the same host port.
func TestController_Reconcile_AppStreams_SamePortAsMain_NoDuplicateBinding(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "mc", Image: "img:v1", Port: 25565}
	c := New("mc", &fakeStore{svc: desired, streams: []store.AppStream{
		{ID: "stream_a", ServiceName: "mc", ContainerPort: 25565, HostPort: 25565, Protocol: store.AppStreamProtocolTCP},
	}}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := []docker.PortBinding{{ContainerPort: 25565, HostIP: "127.0.0.1"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("Ports = %+v, want %+v", got, want)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("second Reconcile() error = %v", err)
	}
	if rt.createCalls != 1 {
		t.Errorf("settled pass created containers: createCalls = %d, want 1", rt.createCalls)
	}
}

// TestController_Reconcile_NoAppStreams_PortsUnchanged confirms a
// service with no streams at all gets byte-identical Ports to before
// this feature existed: just its own main port, no empty stream
// binding appended.
func TestController_Reconcile_NoAppStreams_PortsUnchanged(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt) // fakeStore.streams left nil

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	got := rt.lastCreateSpec.Ports
	want := []docker.PortBinding{{ContainerPort: 80, HostIP: "127.0.0.1"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_AppStreams_StoreError_FailsReconcile is this
// feature's half-success case (CLAUDE.md section 7): ListAppStreamsForService
// failing must fail the whole createAndStart attempt, not silently
// create a container missing its stream's port, which would leave an
// app stream row that the ingress controller can never actually route
// to.
func TestController_Reconcile_AppStreams_StoreError_FailsReconcile(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "pg", Image: "postgres:16", Port: 5432}
	c := New("pg", &fakeStore{svc: desired, streamsErr: errors.New("app_streams table locked")}, rt)

	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want an error when ListAppStreamsForService fails")
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: the container must never be created with an incomplete port set", rt.createCalls)
	}
}

// TestController_Reconcile_InstanceLabel_ReachesContainerSpec confirms
// WithInstanceID stamps internal/spec.InstanceLabelKey into every
// created container's spec, alongside any operator-supplied custom
// labels, without instanceID configured at all leaving Labels exactly
// as the desired service declared it (backward compatible with every
// caller that hasn't adopted cross-instance safety yet).
func TestController_Reconcile_InstanceLabel_ReachesContainerSpec(t *testing.T) {
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Labels: map[string]string{"custom": "operator-set"},
	}

	rt := newFakeRuntime(0)
	c := New("web", &fakeStore{svc: desired}, rt, WithInstanceID("inst-a"))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := map[string]string{"custom": "operator-set", "platform-reserved.instance": "inst-a", "platform-reserved.app": "web"}
	if got := rt.lastCreateSpec.Labels; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Labels = %+v, want %+v", got, want)
	}

	rt2 := newFakeRuntime(0)
	c2 := New("web", &fakeStore{svc: desired}, rt2)
	if _, err := c2.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want2 := map[string]string{"custom": "operator-set", "platform-reserved.app": "web"}
	if got := rt2.lastCreateSpec.Labels; !reflect.DeepEqual(got, want2) {
		t.Errorf("created ContainerSpec.Labels without WithInstanceID = %+v, want %+v", got, want2)
	}
}

// TestController_Reconcile_Command_ReachesContainerSpec confirms
// desired.Command (a compose service's own command:, internal/compose's
// ToDesiredServices) reaches ContainerSpec.Command, and that an unset
// Command leaves ContainerSpec.Command nil rather than an empty slice
// (docker.ContainerSpec.Command's own doc comment: nil means the
// image's own default).
func TestController_Reconcile_Command_ReachesContainerSpec(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "minio", Image: "minio/minio:latest",
		Command: []string{"server", "/data", "--console-address", ":9001"},
	}
	c := New("minio", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	want := []string{"server", "/data", "--console-address", ":9001"}
	if got := rt.lastCreateSpec.Command; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Command = %v, want %v", got, want)
	}
}

func TestController_Reconcile_NoCommand_ContainerSpecCommandStaysNil(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1"}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	if got := rt.lastCreateSpec.Command; got != nil {
		t.Errorf("created ContainerSpec.Command = %v, want nil", got)
	}
}

// TestController_Reconcile_Entrypoint_ReachesContainerSpec mirrors
// TestController_Reconcile_Command_ReachesContainerSpec above for
// desired.Entrypoint.
func TestController_Reconcile_Entrypoint_ReachesContainerSpec(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "postgres", Image: "postgres:16",
		Entrypoint: []string{"docker-entrypoint.sh", "-c", "config_file=/etc/postgresql.conf"},
	}
	c := New("postgres", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	want := []string{"docker-entrypoint.sh", "-c", "config_file=/etc/postgresql.conf"}
	if got := rt.lastCreateSpec.Entrypoint; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Entrypoint = %v, want %v", got, want)
	}
}

func TestController_Reconcile_NoEntrypoint_ContainerSpecEntrypointStaysNil(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1"}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	if got := rt.lastCreateSpec.Entrypoint; got != nil {
		t.Errorf("created ContainerSpec.Entrypoint = %v, want nil", got)
	}
}

// TestController_Reconcile_PullPolicyAlways_ForcesContainerSpecForcePull
// checks that desired.PullPolicy == store.PullPolicyAlways (compose's
// pull_policy: always, internal/compose.ToDesiredServices) reaches
// ContainerSpec.ForcePull, the signal docker.Client.ensureImage uses to
// skip its local-presence check and re-pull even an already-present tag.
func TestController_Reconcile_PullPolicyAlways_ForcesContainerSpecForcePull(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "nginx:latest", PullPolicy: store.PullPolicyAlways}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	if !rt.lastCreateSpec.ForcePull {
		t.Error("created ContainerSpec.ForcePull = false, want true (PullPolicy == store.PullPolicyAlways)")
	}
}

// TestController_Reconcile_NoPullPolicy_ContainerSpecForcePullStaysFalse
// is the regression-safety counterpart: a service with no pull_policy:
// declared (the state every service had before this field existed) must
// keep producing ForcePull false, today's existing pull-if-absent
// behavior.
func TestController_Reconcile_NoPullPolicy_ContainerSpecForcePullStaysFalse(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1"}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	if rt.lastCreateSpec.ForcePull {
		t.Error("created ContainerSpec.ForcePull = true, want false (no pull_policy: declared)")
	}
}

func TestController_Reconcile_FreshDeploy_ReadinessSucceeds(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 200 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
}

func TestController_Reconcile_FreshDeploy_ReadinessFails(t *testing.T) {
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(150*time.Millisecond))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a readiness timeout error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "ReadinessFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=ReadinessFailed", cond)
	}
}

// TestController_Reconcile_FreshDeploy_ReadinessFails_RecordsRolloutFailure
// is F-002's other half: a container that never passes readiness must
// correct the deploy_attempts row a synchronous "succeeded" was already
// written to, not just fail the in-memory condition.
func TestController_Reconcile_FreshDeploy_ReadinessFails_RecordsRolloutFailure(t *testing.T) {
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	rec := &fakeRollouts{}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(150*time.Millisecond), WithRolloutRecorder(rec))

	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want a readiness timeout error")
	}
	if len(rec.failed) != 1 || !strings.HasPrefix(rec.failed[0], "img:v1|") {
		t.Fatalf("rollout failures = %v, want exactly one recorded for img:v1", rec.failed)
	}
}

// TestController_Reconcile_ServiceReadyTimeoutOverride_OutlastsControllerDefault
// proves store.ServiceHealth.ReadyTimeout (app.yaml's health.readyTimeout)
// actually overrides the controller-level readyBudget per deploy: the
// controller is constructed with a 50ms default (too short for the
// server's own 150ms cold start), but this service declares a 2s
// override, so the deploy must still succeed rather than failing at 50ms.
func TestController_Reconcile_ServiceReadyTimeoutOverride_OutlastsControllerDefault(t *testing.T) {
	srv := healthyAfter(150 * time.Millisecond)
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{
			Readiness:    &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond},
			ReadyTimeout: 2 * time.Second,
		},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(50*time.Millisecond))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want success: the service's own 2s readyTimeout should have outlasted the controller's 50ms default", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
}

// TestController_Reconcile_FreshDeploy_OOMKilledDuringReadiness_FastFail
// proves waitReady doesn't wait out its full readyBudget when the
// container it's waiting on gets OOM-killed mid-probe: this is the
// project's own CLAUDE.md's stated main risk in miniature (a deploy
// that fails without ever surfacing why), verified both for speed (must
// return well before readyBudget expires) and for the specific reason
// surfaced (OOMKilledDuringReadiness, not a generic ReadinessFailed).
func TestController_Reconcile_FreshDeploy_OOMKilledDuringReadiness_FastFail(t *testing.T) {
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	target := ContainerName("web", desired.Image, "")
	time.AfterFunc(30*time.Millisecond, func() { rt.crashContainer(target, true, 137) })

	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second))

	start := time.Now()
	result, err := c.Reconcile(context.Background())
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Reconcile() error = nil, want the OOM-kill surfaced as an error")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("Reconcile() took %v, want a fast fail once the container was OOM-killed, well under the 2s readyBudget", elapsed)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "OOMKilledDuringReadiness" {
		t.Errorf("condition = %+v, want Status=False Reason=OOMKilledDuringReadiness", cond)
	}
}

// TestController_Reconcile_FreshDeploy_ExitedDuringReadiness_FastFail is
// the non-OOM sibling: an ordinary crash (e.g. an unhandled panic in the
// app) gets its own reason, ExitedDuringReadiness, distinct from
// OOMKilledDuringReadiness above, so an operator can tell "the process
// itself crashed" apart from "the kernel killed it for using too much
// memory" without opening a shell to inspect the container by hand.
func TestController_Reconcile_FreshDeploy_ExitedDuringReadiness_FastFail(t *testing.T) {
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	target := ContainerName("web", desired.Image, "")
	time.AfterFunc(30*time.Millisecond, func() { rt.crashContainer(target, false, 1) })

	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second))

	start := time.Now()
	result, err := c.Reconcile(context.Background())
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Reconcile() error = nil, want the crash surfaced as an error")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("Reconcile() took %v, want a fast fail once the container exited, well under the 2s readyBudget", elapsed)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "ExitedDuringReadiness" {
		t.Errorf("condition = %+v, want Status=False Reason=ExitedDuringReadiness", cond)
	}
}

// TestController_Reconcile_FreshDeploy_CrashedBeforePortBind_ReportsExitedDuringReadiness
// covers a narrower, more common crash shape than the two FastFail tests
// above: a container that dies before Docker ever publishes a port at
// all (e.g. a bad env var causing an immediate panic), so waitReady's
// own primaryAddr call fails before the readiness probe or
// watchForCrash race ever starts. Without the exitedCrash check on that
// path, this used to leak primaryAddr's low-level "no published ports
// to probe" message as a generic ReadinessFailed instead of the crash
// reason an operator actually needs.
func TestController_Reconcile_FreshDeploy_CrashedBeforePortBind_ReportsExitedDuringReadiness(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	target := ContainerName("web", desired.Image, "")
	rt.setExitState(target, &docker.ExitState{Running: false, ExitCode: 1})

	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second))

	start := time.Now()
	result, err := c.Reconcile(context.Background())
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Reconcile() error = nil, want the pre-port-bind crash surfaced as an error")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("Reconcile() took %v, want a fast fail, well under the 2s readyBudget", elapsed)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "ExitedDuringReadiness" {
		t.Errorf("condition = %+v, want Status=False Reason=ExitedDuringReadiness", cond)
	}
	if strings.Contains(cond.Message, "no published ports to probe") {
		t.Errorf("condition message = %q, leaked the generic primaryAddr error instead of the crash reason", cond.Message)
	}
}

// runtimeWithoutExitState wraps a docker.Runtime to deliberately hide
// any docker.ExitStateInspector implementation the underlying concrete
// type might have (Go only promotes docker.Runtime's own method set
// through this embedding, not fakeRuntime's extra InspectExitState),
// simulating a Runtime that can't distinguish "still starting" from
// "already exited" (the gRPC agent transport, or any future
// docker.Runtime implementation that doesn't add this optional
// capability): waitReady must fall back to its pre-existing behavior in
// that case, not panic or silently misbehave.
type runtimeWithoutExitState struct {
	docker.Runtime
}

func TestController_Reconcile_FreshDeploy_NoExitStateInspector_FallsBackToFullBudget(t *testing.T) {
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	target := ContainerName("web", desired.Image, "")
	time.AfterFunc(30*time.Millisecond, func() { rt.crashContainer(target, true, 137) })

	c := New("web", &fakeStore{svc: desired}, runtimeWithoutExitState{rt}, WithReadyBudget(150*time.Millisecond))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a readiness timeout error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "ReadinessFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=ReadinessFailed: no ExitStateInspector available, so no fast-fail reason", cond)
	}
}

func TestController_Reconcile_AlreadyRunning_NoOp(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, true)

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (already converged, must be a no-op)", rt.createCalls)
	}
}

func TestController_Reconcile_RestartAfterCrash(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, false) // exists, not running: crashed

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed (restart path re-verifies readiness)", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (a crashed container is restarted, not recreated)", rt.createCalls)
	}
}

// TestController_Reconcile_RestartAfterCrash_EnsuresNetworkFirst covers
// the gap that let a stopped container become permanently stuck: its
// per-app network can go missing between reconcile passes (an operator
// running docker network prune, or any other external interference this
// codebase can't prevent), and Start alone can never recover from that,
// only EnsureNetwork followed by Start can.
func TestController_Reconcile_RestartAfterCrash_EnsuresNetworkFirst(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, AppID: "myapp"}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, false) // exists, not running, its network may or may not still exist

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.ensureNetworkCalls != 1 {
		t.Errorf("ensureNetworkCalls = %d, want 1: a stopped container's network must be re-ensured before Start, not just created fresh", rt.ensureNetworkCalls)
	}
}

// TestController_Reconcile_RestartAfterCrash_EnsureNetworkFails_StartNeverCalled
// is the half-succeeded case reconciler tests must cover for
// this path: if the network can't be re-ensured, Start must never run
// against a container whose network isn't there, and the container must
// stay stopped rather than being reported as recovered.
func TestController_Reconcile_RestartAfterCrash_EnsureNetworkFails_StartNeverCalled(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.ensureNetworkErr = errors.New("network not found")
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, AppID: "myapp"}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, false)

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "EnsureNetworkFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=EnsureNetworkFailed", cond)
	}
	state, _ := rt.InspectByName(context.Background(), target)
	if state.Running {
		t.Error("container reported Running after a failed EnsureNetwork; Start must never have been reached")
	}
}

// TestController_Reconcile_RestartAfterCrash_StartFails_RecreatesAndRecovers
// covers the case live testing found: EnsureNetwork succeeds (the
// network genuinely exists) but Start still fails on the existing
// container, e.g. one whose first-ever Start already failed and left it
// with no real network binding, unrecoverable by retrying Start no
// matter how many times the network itself is re-ensured. The
// controller must remove that broken container and recreate it fresh
// rather than reporting a permanent StartFailed forever.
func TestController_Reconcile_RestartAfterCrash_StartFails_RecreatesAndRecovers(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, AppID: "myapp"}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, false)
	rt.startErrOnce = errors.New("network not found")

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want the broken container recovered by recreation", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.removeCalls != 1 {
		t.Errorf("removeCalls = %d, want 1 (the broken container must be removed before recreating)", rt.removeCalls)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1 (recreated fresh after the broken Start)", rt.createCalls)
	}
	state, _ := rt.InspectByName(context.Background(), target)
	if state == nil || !state.Running {
		t.Errorf("state = %+v, want a running container after recovery", state)
	}
}

// TestController_Reconcile_RestartAfterCrash_StartFails_RemoveAlsoFails is
// the half-succeeded case reconciler tests must cover: if the
// broken container can't even be removed, the controller must report
// both failures clearly rather than silently losing the original Start
// error or claiming success.
func TestController_Reconcile_RestartAfterCrash_StartFails_RemoveAlsoFails(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, AppID: "myapp"}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, false)
	rt.startErrOnce = errors.New("network not found")
	rt.removeErr = errors.New("permission denied")

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StartFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=StartFailed", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must never attempt to recreate a container it couldn't remove", rt.createCalls)
	}
}

// TestController_Reconcile_RestartAfterCrash_StartFails_RecreateAlsoFails
// is the other half-succeeded case: the broken container is removed
// successfully, but the fresh Create also fails (e.g. the underlying
// problem is not this one container at all). Must report CreateFailed,
// not silently retry Start against a container that no longer exists.
func TestController_Reconcile_RestartAfterCrash_StartFails_RecreateAlsoFails(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, AppID: "myapp"}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, false)
	rt.startErrOnce = errors.New("network not found")
	rt.createErr = errors.New("docker daemon unavailable")

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CreateFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=CreateFailed", cond)
	}
	if rt.removeCalls != 1 {
		t.Errorf("removeCalls = %d, want 1: the broken container must still be removed even though recreation then fails", rt.removeCalls)
	}
}

func TestController_Reconcile_Redeploy_CleansUpOldContainer(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	oldTarget := ContainerName("web", "img:v1", "")
	rt.seed(oldTarget, true)

	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 200 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}

	newTarget := ContainerName("web", "img:v2", "")
	names := rt.names()
	if len(names) != 1 || names[0] != newTarget {
		t.Errorf("containers after redeploy = %v, want exactly [%s] (old must be cleaned up, only after new is healthy)", names, newTarget)
	}
}

// An app created for a git build carries spec.PendingImageTag until its
// first build finishes. Reconciling it as a real image produces a
// registry "pull access denied ... may require docker login" that reads
// as a broken deploy to an operator running "apps status", when nothing
// is broken at all.
func TestController_Reconcile_PendingImage_AwaitsFirstBuild(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.createErr = errors.New("Error response from daemon: pull access denied for local/web, repository does not exist or may require 'docker login'")
	desired := &store.DesiredService{Name: "web", Image: "local/web:pending", Port: 3000}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "AwaitingFirstBuild" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=AwaitingFirstBuild", cond)
	}
	if strings.Contains(strings.ToLower(cond.Message), "pull") || strings.Contains(strings.ToLower(cond.Message), "docker login") {
		t.Errorf("condition message = %q, want nothing docker-pull-shaped while the first build is still pending", cond.Message)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (a placeholder tag names no real image, so nothing should be pulled or created)", rt.createCalls)
	}
}

func TestController_Reconcile_Suspended_RemovesRunningContainers(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Suspended: true}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, true)

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "Suspended" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=Suspended", cond)
	}
	if names := rt.names(); len(names) != 0 {
		t.Errorf("containers after suspend = %v, want none", names)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (suspend must never create a container)", rt.createCalls)
	}
}

func TestController_Reconcile_Suspended_RemoveFails_ReportsNotReady(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Suspended: true}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, true)
	rt.removeErr = errors.New("permission denied")

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the removal failure to surface: a suspend that failed to stop the container must not be reported as done")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "SuspendFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=SuspendFailed", cond)
	}
}

func TestController_Reconcile_Suspended_NoContainers_NoOp(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Suspended: true}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "Suspended" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=Suspended", cond)
	}
	if names := rt.names(); len(names) != 0 {
		t.Errorf("containers after suspend = %v, want none", names)
	}
}

func TestController_Reconcile_Suspended_ListsContainersOnce(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Suspended: true}

	c := New("web", &fakeStore{svc: desired}, rt)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.listCalls != 1 {
		t.Errorf("ListByPrefix calls = %d, want 1", rt.listCalls)
	}
}

func TestController_Teardown_RemovesRunningContainers(t *testing.T) {
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, true)

	c := New("web", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}
	if names := rt.names(); len(names) != 0 {
		t.Errorf("containers after teardown = %v, want none", names)
	}
}

func TestController_Teardown_RemoveFails_ReturnsError(t *testing.T) {
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, true)
	rt.removeErr = errors.New("permission denied")

	c := New("web", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err == nil {
		t.Fatal("Teardown() error = nil, want the removal failure to surface")
	}
}

func TestController_Teardown_ContainerAlreadyGone_Succeeds(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.seed(ContainerName("web", "img:v1", ""), true)
	rt.stopErr = errors.New("docker: stop container abc: Error response from daemon: No such container: abc")
	rt.removeErr = errors.New("docker: remove container abc: Error response from daemon: No such container: abc")

	c := New("web", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v, want nil for a container already gone", err)
	}
}

func TestController_Teardown_NoContainers_NoOp(t *testing.T) {
	rt := newFakeRuntime(0)
	c := New("web", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}
}

// TestController_Teardown_DoesNotRemoveOtherInstanceContainers proves the
// cross-instance-safety bug this guard exists for: two separate
// control-plane instances (WithInstanceID "inst-a"/"inst-b") sharing one
// Docker daemon, each with their own "web" service that happens to
// resolve to the exact same content-hashed container name (identical
// image, identical restart nonce, the same collision ownsContainer's own
// doc comment already accepts as possible once a name matches). Without
// the instance-ownership check, instance A's Teardown would see
// instance B's identically-named container as its own leftover and
// remove it.
func TestController_Teardown_DoesNotRemoveOtherInstanceContainers(t *testing.T) {
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "")
	rt.seedLabeled(target, true, map[string]string{"platform-reserved.instance": "inst-b"})

	c := New("web", &fakeStore{}, rt, WithInstanceID("inst-a"))
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}

	if names := rt.names(); len(names) != 1 || names[0] != target {
		t.Errorf("containers after teardown = %v, want %q untouched (belongs to a different control-plane instance)", names, target)
	}
}

// TestController_Teardown_RemovesOwnInstanceContainers is the positive
// counterpart: with WithInstanceID configured, this instance's own
// correctly-labeled container is still torn down exactly as before.
func TestController_Teardown_RemovesOwnInstanceContainers(t *testing.T) {
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "")
	rt.seedLabeled(target, true, map[string]string{"platform-reserved.instance": "inst-a"})

	c := New("web", &fakeStore{}, rt, WithInstanceID("inst-a"))
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}

	if names := rt.names(); len(names) != 0 {
		t.Errorf("containers after teardown = %v, want none (this instance's own container)", names)
	}
}

// TestController_Teardown_UnlabeledContainer_StillRemoved_UpgradeSafety
// covers the deliberate backward-compatibility carve-out in ownsInstance:
// a container created before instance labeling existed (or by a Runtime
// that doesn't stamp it) carries no label at all, not a foreign one, and
// must still be cleaned up by its own instance rather than becoming a
// permanent zombie after an upgrade.
func TestController_Teardown_UnlabeledContainer_StillRemoved_UpgradeSafety(t *testing.T) {
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, true) // no labels at all

	c := New("web", &fakeStore{}, rt, WithInstanceID("inst-a"))
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}

	if names := rt.names(); len(names) != 0 {
		t.Errorf("containers after teardown = %v, want none (unlabeled pre-upgrade container, still this instance's own)", names)
	}
}

func TestController_Reconcile_CleanupFailure_StillReportsReadyButErrors(t *testing.T) {
	rt := newFakeRuntime(0)
	oldTarget := ContainerName("web", "img:v1", "")
	rt.seed(oldTarget, true)
	rt.removeErr = errors.New("permission denied")

	desired := &store.DesiredService{Name: "web", Image: "img:v2", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the cleanup error to surface")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition.Status = %v, want True: the new container IS healthy and serving despite cleanup failing", cond.Status)
	}
	if cond.Reason != "RunningStaleCleanupFailed" {
		t.Errorf("condition.Reason = %q, want RunningStaleCleanupFailed", cond.Reason)
	}
}

func TestController_Reconcile_NoPort_SkipsProbeEntirely(t *testing.T) {
	// A worker service: nothing listens on a port, so nothing to probe,
	// even if (inconsistently) a Health block were present.
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "worker", Image: "img:v1", Port: 0,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz"}},
	}
	c := New("worker", &fakeStore{svc: desired}, rt, WithReadyBudget(50*time.Millisecond))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil (no port means nothing to probe)", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}
}

func TestController_Reconcile_DoesNotTouchDifferentServiceContainers(t *testing.T) {
	// internal/spec's service-name validation (nameLike) permits hyphens
	// freely, so "web" and "web-worker" are both valid, distinct service
	// names. ListByPrefix("web-") is a bare string-prefix match: without
	// an exact-ownership check, reconciling "web" would find
	// "web-worker"'s container (its name also starts with "web-") and
	// treat it as a stale leftover of "web" itself, stopping and
	// removing an entirely different, live service's container.
	rt := newFakeRuntime(0)
	otherServiceContainer := ContainerName("web-worker", "img:v9", "")
	rt.seed(otherServiceContainer, true)

	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}

	if rt.removeCalls != 0 {
		t.Errorf("removeCalls = %d, want 0: reconciling %q must never remove %q's container", rt.removeCalls, "web", "web-worker")
	}
	found := false
	for _, n := range rt.names() {
		if n == otherServiceContainer {
			found = true
		}
	}
	if !found {
		t.Errorf("containers after reconcile = %v, want %q (another service's container) still present", rt.names(), otherServiceContainer)
	}
}

func TestController_Reconcile_CreateSucceedsStartFails_HalfSucceeded(t *testing.T) {
	// The half-succeeded case this codebase's testing standard
	// explicitly requires a test for: create succeeds (a container now
	// exists) but start fails (it isn't running). This proves Reconcile
	// reports that honestly as a
	// failure, and that the next call recovers by recreating the
	// container: Docker can restart a failed first start without its port
	// bindings, so the half-created one is removed rather than reused.
	rt := newFakeRuntime(0)
	rt.startErr = errors.New("start failed")

	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the start failure to propagate")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CreateFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=CreateFailed", cond)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1 (create succeeded before start failed)", rt.createCalls)
	}

	rt.startErr = nil
	result2, err2 := c.Reconcile(context.Background())
	if err2 != nil {
		t.Fatalf("second Reconcile() error = %v, want nil: must recover from the half-succeeded state", err2)
	}
	cond2 := conditionOf(t, result2)
	if cond2.Status != reconcile.ConditionTrue || cond2.Reason != "Deployed" {
		t.Errorf("second reconcile condition = %+v, want Status=True Reason=Deployed (recovered from half-succeeded create)", cond2)
	}
	if rt.createCalls != 2 {
		t.Errorf("createCalls after recovery = %d, want 2: the half-created container must be recreated, not restarted", rt.createCalls)
	}
}

func TestController_Reconcile_Redeploy_ReadinessFails_OldContainerSurvives(t *testing.T) {
	// TestController_Reconcile_FreshDeploy_ReadinessFails covers a
	// from-scratch deploy with nothing to lose; this covers the
	// higher-stakes case: a redeploy whose new container never becomes
	// ready must never touch the old, still-serving container. Old is
	// stopped only after new is confirmed ready, never before or
	// instead.
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	oldTarget := ContainerName("web", "img:v1", "")
	rt.seed(oldTarget, true)

	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(150*time.Millisecond))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a readiness timeout error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "ReadinessFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=ReadinessFailed", cond)
	}

	if rt.removeCalls != 0 {
		t.Errorf("removeCalls = %d, want 0: the old container must never be removed when the new one's readiness probe fails", rt.removeCalls)
	}
	found := false
	for _, n := range rt.names() {
		if n == oldTarget {
			found = true
		}
	}
	if !found {
		t.Errorf("containers after failed redeploy = %v, want old container %q still present and serving", rt.names(), oldTarget)
	}
}

func TestOwnsContainer(t *testing.T) {
	tests := []struct {
		name        string
		serviceName string
		container   string
		want        bool
	}{
		{name: "exact match", serviceName: "web", container: ContainerName("web", "img:v1", ""), want: true},
		{name: "different service that happens to prefix-match", serviceName: "web", container: ContainerName("web-worker", "img:v1", ""), want: false},
		{name: "unrelated name", serviceName: "web", container: "totally-unrelated", want: false},
		{name: "right prefix, wrong suffix length", serviceName: "web", container: "web-abc", want: false},
		{name: "right prefix, non-hex suffix", serviceName: "web", container: "web-zzzzzzzz", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ownsContainer(tt.serviceName, tt.container); got != tt.want {
				t.Errorf("ownsContainer(%q, %q) = %v, want %v", tt.serviceName, tt.container, got, tt.want)
			}
		})
	}
}

// fakeSecretResolver is a hand-written fake for SecretResolver, the same
// pattern every other fake in this file uses: a set of (service, key)
// pairs mapped to plaintext values, standing in for a real
// secrets.Manager without a master key or database.
type fakeSecretResolver struct {
	values       map[string]string
	existsErr    error
	resolveErr   error
	existsCalls  int
	resolveCalls int
}

func newFakeSecretResolver(values map[string]string) *fakeSecretResolver {
	return &fakeSecretResolver{values: values}
}

func (f *fakeSecretResolver) Exists(_ context.Context, serviceName, envKey string) (bool, error) {
	f.existsCalls++
	if f.existsErr != nil {
		return false, f.existsErr
	}
	_, ok := f.values[serviceName+"/"+envKey]
	return ok, nil
}

func (f *fakeSecretResolver) Resolve(_ context.Context, serviceName, envKey string) (string, error) {
	f.resolveCalls++
	if f.resolveErr != nil {
		return "", f.resolveErr
	}
	return f.values[serviceName+"/"+envKey], nil
}

func TestController_Reconcile_SecretEnv_NoResolverConfigured_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		SecretEnv: []store.SecretEnvRef{{Name: "API_KEY"}},
	}
	c := New("web", &fakeStore{svc: desired}, rt) // no WithSecretResolver

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a failure: a secret-backed env var with no resolver configured must never silently start a container missing it")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CreateFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=CreateFailed", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must never call Create with an unresolved secret", rt.createCalls)
	}
}

func TestController_Reconcile_SecretEnv_Resolved_MergedIntoContainerEnv(t *testing.T) {
	rt := newFakeRuntime(0)
	resolver := newFakeSecretResolver(map[string]string{"web/API_KEY": "sk-real-value"})
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Env:       map[string]string{"NODE_ENV": "production"},
		SecretEnv: []store.SecretEnvRef{{Name: "API_KEY"}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithSecretResolver(resolver))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}

	if got := rt.lastCreateEnv["API_KEY"]; got != "sk-real-value" {
		t.Errorf("container env API_KEY = %q, want the resolved secret value", got)
	}
	if got := rt.lastCreateEnv["NODE_ENV"]; got != "production" {
		t.Errorf("container env NODE_ENV = %q, want the literal value preserved alongside the resolved secret", got)
	}
}

func TestController_Reconcile_SecretEnv_OptionalUnsetSecret_OmittedNotFailed(t *testing.T) {
	rt := newFakeRuntime(0)
	resolver := newFakeSecretResolver(nil) // nothing set
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		SecretEnv: []store.SecretEnvRef{{Name: "OPTIONAL_FLAG"}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithSecretResolver(resolver))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want an unset optional secret to be omitted, not fail reconcile", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}
	if _, exists := rt.lastCreateEnv["OPTIONAL_FLAG"]; exists {
		t.Error("container env contains OPTIONAL_FLAG, want it omitted since no value was ever set")
	}
}

func TestController_Reconcile_SecretEnv_ResolverErrorPropagates(t *testing.T) {
	rt := newFakeRuntime(0)
	resolver := newFakeSecretResolver(map[string]string{"web/API_KEY": "value"})
	resolver.resolveErr = errors.New("master key not configured")
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		SecretEnv: []store.SecretEnvRef{{Name: "API_KEY"}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithSecretResolver(resolver))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the resolver's error to propagate")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse {
		t.Errorf("condition = %+v, want Status=False", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

func TestController_Reconcile_NoSecretEnv_ResolverNeverCalled(t *testing.T) {
	// A service with no secret-backed env vars must not pay any cost for
	// a configured resolver it doesn't need.
	rt := newFakeRuntime(0)
	resolver := newFakeSecretResolver(nil)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt, WithSecretResolver(resolver))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if resolver.existsCalls != 0 || resolver.resolveCalls != 0 {
		t.Errorf("resolver calls = exists:%d resolve:%d, want 0/0", resolver.existsCalls, resolver.resolveCalls)
	}
}

// TestController_ResolveEnv_SecretWinsOnKeyCollision pins down
// resolveEnv's merge precedence directly (rather than only observing it
// indirectly through Reconcile, as the tests above do): when
// desired.Env and desired.SecretEnv declare the same key, the
// secret-resolved value must win, deterministically, every time. See
// the doc comment on resolveEnv for why that's the intended precedence
// rather than an accident of map iteration order.
func TestController_ResolveEnv_SecretWinsOnKeyCollision(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		secretEnv []string
		secrets   map[string]string // "service/key" -> value, per fakeSecretResolver's convention
		want      map[string]string
	}{
		{
			name:      "same key in both: secret overwrites the literal",
			env:       map[string]string{"X": "plain"},
			secretEnv: []string{"X"},
			secrets:   map[string]string{"web/X": "secret-value"},
			want:      map[string]string{"X": "secret-value"},
		},
		{
			name:      "no key overlap: literal and secret both survive untouched",
			env:       map[string]string{"OTHER": "literal-value"},
			secretEnv: []string{"API_KEY"},
			secrets:   map[string]string{"web/API_KEY": "secret-value"},
			want:      map[string]string{"OTHER": "literal-value", "API_KEY": "secret-value"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolver := newFakeSecretResolver(tt.secrets)
			desired := &store.DesiredService{
				Name:      "web",
				Env:       tt.env,
				SecretEnv: store.SecretEnvRefsFromNames(tt.secretEnv),
			}
			c := New("web", &fakeStore{}, newFakeRuntime(0), WithSecretResolver(resolver))

			got, err := c.resolveEnv(context.Background(), desired)
			if err != nil {
				t.Fatalf("resolveEnv() error = %v", err)
			}
			if len(got) != len(tt.want) {
				t.Errorf("resolveEnv() = %v, want %v", got, tt.want)
			}
			for k, wantV := range tt.want {
				if gotV := got[k]; gotV != wantV {
					t.Errorf("resolveEnv()[%q] = %q, want %q", k, gotV, wantV)
				}
			}
		})
	}
}

// fakeStorageTargetStore is a hand-written fake for StorageTargetStore,
// the same pattern every other fake in this file uses: a set of
// pre-seeded store.BackupTarget rows, standing in for a real *store.DB
// without a real database.
type fakeStorageTargetStore struct {
	targets map[string]store.BackupTarget
	err     error
	calls   int
}

func (f *fakeStorageTargetStore) GetBackupTarget(_ context.Context, id string) (store.BackupTarget, error) {
	f.calls++
	if f.err != nil {
		return store.BackupTarget{}, f.err
	}
	target, ok := f.targets[id]
	if !ok {
		return store.BackupTarget{}, store.ErrBackupTargetNotFound
	}
	return target, nil
}

func TestController_Reconcile_NoStorageTarget_Unaffected(t *testing.T) {
	// A service with no StorageTargetID must reconcile identically
	// whether or not WithStorageTargets/WithSecretResolver are
	// configured, and must never pay any cost (a lookup call) for either.
	rt := newFakeRuntime(0)
	storageStore := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{}}
	secretResolver := newFakeSecretResolver(nil)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Env: map[string]string{"NODE_ENV": "production"},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithStorageTargets(storageStore), WithSecretResolver(secretResolver))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}
	if storageStore.calls != 0 {
		t.Errorf("GetBackupTarget calls = %d, want 0: a service with no StorageTargetID must never look one up", storageStore.calls)
	}
	for _, key := range []string{"S3_BUCKET", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_ENDPOINT", "S3_REGION"} {
		if _, exists := rt.lastCreateEnv[key]; exists {
			t.Errorf("container env contains %s, want it absent: no storage target is attached", key)
		}
	}
	if got := rt.lastCreateEnv["NODE_ENV"]; got != "production" {
		t.Errorf("container env NODE_ENV = %q, want the literal value preserved", got)
	}
}

func TestController_Reconcile_StorageTarget_Injected_MergedIntoContainerEnv(t *testing.T) {
	rt := newFakeRuntime(0)
	storageStore := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{
		"bkt_1": {ID: "bkt_1", Name: "app-bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Region: "auto", Bucket: "app-data"},
	}}
	secretResolver := newFakeSecretResolver(map[string]string{
		"backup-target/bkt_1/access_key_id":     "AKIA_REAL",
		"backup-target/bkt_1/secret_access_key": "sk-real-secret",
	})
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Env:             map[string]string{"NODE_ENV": "production"},
		StorageTargetID: "bkt_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithStorageTargets(storageStore), WithSecretResolver(secretResolver))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}

	want := map[string]string{
		"NODE_ENV":             "production",
		"S3_BUCKET":            "app-data",
		"S3_ENDPOINT":          "https://r2.example.com",
		"S3_REGION":            "auto",
		"S3_ACCESS_KEY_ID":     "AKIA_REAL",
		"S3_SECRET_ACCESS_KEY": "sk-real-secret",
	}
	for k, wantV := range want {
		if gotV := rt.lastCreateEnv[k]; gotV != wantV {
			t.Errorf("container env %s = %q, want %q", k, gotV, wantV)
		}
	}
}

// TestController_Reconcile_StorageTarget_AWSProviderOmitsEndpointAndRegion
// proves resolveStorageEnv's own doc comment: an "aws" provider target
// with no Endpoint/Region set (store.BackupTarget's own documented
// meaning for that provider) must not inject an empty S3_ENDPOINT/
// S3_REGION some S3-compatible client library would otherwise try to
// dial or misinterpret.
func TestController_Reconcile_StorageTarget_AWSProviderOmitsEndpointAndRegion(t *testing.T) {
	rt := newFakeRuntime(0)
	storageStore := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{
		"bkt_1": {ID: "bkt_1", Name: "app-bucket", Provider: store.BackupProviderAWS, Bucket: "app-data"},
	}}
	secretResolver := newFakeSecretResolver(map[string]string{
		"backup-target/bkt_1/access_key_id":     "AKIA_REAL",
		"backup-target/bkt_1/secret_access_key": "sk-real-secret",
	})
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		StorageTargetID: "bkt_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithStorageTargets(storageStore), WithSecretResolver(secretResolver))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	for _, key := range []string{"S3_ENDPOINT", "S3_REGION"} {
		if _, exists := rt.lastCreateEnv[key]; exists {
			t.Errorf("container env contains %s, want it absent for an aws-provider target with no explicit endpoint/region", key)
		}
	}
	if got := rt.lastCreateEnv["S3_BUCKET"]; got != "app-data" {
		t.Errorf("container env S3_BUCKET = %q, want app-data", got)
	}
}

func TestController_Reconcile_StorageTarget_NoStorageTargetStoreConfigured_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	secretResolver := newFakeSecretResolver(map[string]string{
		"backup-target/bkt_1/access_key_id":     "AKIA_REAL",
		"backup-target/bkt_1/secret_access_key": "sk-real-secret",
	})
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		StorageTargetID: "bkt_1",
	}
	// No WithStorageTargets.
	c := New("web", &fakeStore{svc: desired}, rt, WithSecretResolver(secretResolver))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a failure: a storage target with no store configured must never silently start a container missing its credentials")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse {
		t.Errorf("condition = %+v, want Status=False", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

func TestController_Reconcile_StorageTarget_NoSecretResolverConfigured_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	storageStore := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{
		"bkt_1": {ID: "bkt_1", Name: "app-bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "app-data"},
	}}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		StorageTargetID: "bkt_1",
	}
	// No WithSecretResolver.
	c := New("web", &fakeStore{svc: desired}, rt, WithStorageTargets(storageStore))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a failure: a storage target with no secret resolver configured must never silently start a container missing its credentials")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse {
		t.Errorf("condition = %+v, want Status=False", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

func TestController_Reconcile_StorageTarget_EmptyKey_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	storageStore := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{"bkt_1": {ID: "bkt_1", Provider: store.BackupProviderAWS, Bucket: "app-data"}}}
	secretResolver := newFakeSecretResolver(map[string]string{"backup-target/bkt_1/access_key_id": "", "backup-target/bkt_1/secret_access_key": ""})
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, StorageTargetID: "bkt_1"}
	c := New("web", &fakeStore{svc: desired}, rt, WithStorageTargets(storageStore), WithSecretResolver(secretResolver))
	if _, err := c.Reconcile(context.Background()); err == nil || rt.createCalls != 0 {
		t.Fatalf("Reconcile() error = %v, createCalls = %d, want a failure and no container", err, rt.createCalls)
	}
}

func TestController_Reconcile_StorageTarget_UnknownTarget_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	storageStore := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{}} // empty: bkt_1 doesn't exist
	secretResolver := newFakeSecretResolver(nil)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		StorageTargetID: "bkt_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithStorageTargets(storageStore), WithSecretResolver(secretResolver))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the backup target lookup failure to propagate")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse {
		t.Errorf("condition = %+v, want Status=False", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

// fakeRegistryCredentialStore is a hand-written fake for
// RegistryCredentialStore, the same pattern fakeStorageTargetStore
// above uses.
type fakeRegistryCredentialStore struct {
	credentials map[string]store.RegistryCredential
}

func (f *fakeRegistryCredentialStore) GetRegistryCredential(_ context.Context, id string) (store.RegistryCredential, error) {
	cred, ok := f.credentials[id]
	if !ok {
		return store.RegistryCredential{}, store.ErrRegistryCredentialNotFound
	}
	return cred, nil
}

func (f *fakeRegistryCredentialStore) GetRegistryCredentialByHost(_ context.Context, host string) (store.RegistryCredential, error) {
	for _, cred := range f.credentials {
		if strings.EqualFold(cred.RegistryHost, host) {
			return cred, nil
		}
	}
	return store.RegistryCredential{}, store.ErrRegistryCredentialNotFound
}

func TestController_Reconcile_RegistryCredential_ResolvedIntoPullAuth(t *testing.T) {
	rt := newFakeRuntime(0)
	credStore := &fakeRegistryCredentialStore{credentials: map[string]store.RegistryCredential{
		"regcred_1": {ID: "regcred_1", Name: "ghcr-bot", RegistryHost: "ghcr.io", Username: "bot"},
	}}
	secretResolver := newFakeSecretResolver(map[string]string{ //nolint:gosec // fake fixture, not a real credential
		"registry-credential/regcred_1/password": "gh-token-real",
	})
	desired := &store.DesiredService{
		Name: "web", Image: "ghcr.io/org/app:v1", Port: 80,
		RegistryCredentialID: "regcred_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithRegistryCredentials(credStore), WithSecretResolver(secretResolver))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	auth := rt.lastCreateSpec.RegistryAuth
	if auth == nil {
		t.Fatal("lastCreateSpec.RegistryAuth = nil, want it set")
	}
	if auth.Username != "bot" || auth.Password != "gh-token-real" {
		t.Errorf("RegistryAuth = %+v, want Username=bot Password=gh-token-real", auth)
	}
}

func TestController_Reconcile_RegistryCredential_MatchedByImageHost(t *testing.T) {
	credStore := &fakeRegistryCredentialStore{credentials: map[string]store.RegistryCredential{
		"regcred_1": {ID: "regcred_1", Name: "ghcr-bot", RegistryHost: "ghcr.io", Username: "bot"},
	}}
	secretResolver := newFakeSecretResolver(map[string]string{ //nolint:gosec // fake fixture, not a real credential
		"registry-credential/regcred_1/password": "gh-token-real",
	})
	for _, tc := range []struct {
		image    string
		enabled  bool
		wantUser string
	}{
		{"ghcr.io/org/app:v1", true, "bot"},
		{"ghcr.io/org/app:v1", false, ""},
		{"docker.io/org/app:v1", true, ""},
	} {
		t.Run(tc.image, func(t *testing.T) {
			rt := newFakeRuntime(0)
			desired := &store.DesiredService{Name: "web", Image: tc.image, Port: 80}
			c := New("web", &fakeStore{svc: desired}, rt, WithRegistryCredentials(credStore), WithSecretResolver(secretResolver),
				WithRegistryCredentialHostMatch(func(context.Context) bool { return tc.enabled }))

			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			auth := rt.lastCreateSpec.RegistryAuth
			switch {
			case tc.wantUser == "" && auth != nil:
				t.Errorf("RegistryAuth = %+v, want an anonymous pull for a host with no credential", auth)
			case tc.wantUser != "" && (auth == nil || auth.Username != tc.wantUser || auth.Password != "gh-token-real"):
				t.Errorf("RegistryAuth = %+v, want the stored ghcr.io credential", auth)
			}
		})
	}
}

func TestController_Reconcile_NoRegistryCredential_Unaffected(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "public/app:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.lastCreateSpec.RegistryAuth != nil {
		t.Errorf("RegistryAuth = %+v, want nil for a service with no RegistryCredentialID", rt.lastCreateSpec.RegistryAuth)
	}
}

func TestController_Reconcile_RegistryCredential_NoStoreConfigured_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	secretResolver := newFakeSecretResolver(map[string]string{ //nolint:gosec // fake fixture, not a real credential
		"registry-credential/regcred_1/password": "gh-token-real",
	})
	desired := &store.DesiredService{
		Name: "web", Image: "ghcr.io/org/app:v1", Port: 80,
		RegistryCredentialID: "regcred_1",
	}
	// No WithRegistryCredentials.
	c := New("web", &fakeStore{svc: desired}, rt, WithSecretResolver(secretResolver))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a failure: a registry credential with no store configured must never silently attempt an unauthenticated pull")
	}
	if conditionOf(t, result).Status != reconcile.ConditionFalse {
		t.Errorf("condition status = %v, want False", conditionOf(t, result).Status)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

func TestController_Reconcile_RegistryCredential_NoSecretResolverConfigured_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	credStore := &fakeRegistryCredentialStore{credentials: map[string]store.RegistryCredential{
		"regcred_1": {ID: "regcred_1", Name: "ghcr-bot", RegistryHost: "ghcr.io", Username: "bot"},
	}}
	desired := &store.DesiredService{
		Name: "web", Image: "ghcr.io/org/app:v1", Port: 80,
		RegistryCredentialID: "regcred_1",
	}
	// No WithSecretResolver.
	c := New("web", &fakeStore{svc: desired}, rt, WithRegistryCredentials(credStore))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a failure: a registry credential with no secret resolver configured must never silently attempt an unauthenticated pull")
	}
	if conditionOf(t, result).Status != reconcile.ConditionFalse {
		t.Errorf("condition status = %v, want False", conditionOf(t, result).Status)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

func TestController_Reconcile_RegistryCredential_Unknown_FailsLoudly(t *testing.T) {
	rt := newFakeRuntime(0)
	credStore := &fakeRegistryCredentialStore{credentials: map[string]store.RegistryCredential{}} // empty: regcred_1 doesn't exist
	secretResolver := newFakeSecretResolver(nil)
	desired := &store.DesiredService{
		Name: "web", Image: "ghcr.io/org/app:v1", Port: 80,
		RegistryCredentialID: "regcred_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithRegistryCredentials(credStore), WithSecretResolver(secretResolver))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the registry credential lookup failure to propagate")
	}
	if conditionOf(t, result).Status != reconcile.ConditionFalse {
		t.Errorf("condition status = %v, want False", conditionOf(t, result).Status)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

// TestController_ResolveEnv_StorageTargetWinsOnKeyCollision pins down
// resolveEnv's documented final-precedence rule directly: a storage
// target's resolved S3_* values must win over both a same-named literal
// env var and a same-named resolved secret, deterministically, every
// time.
func TestController_ResolveEnv_StorageTargetWinsOnKeyCollision(t *testing.T) {
	storageStore := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{
		"bkt_1": {ID: "bkt_1", Bucket: "real-bucket"},
	}}
	secretResolver := newFakeSecretResolver(map[string]string{
		"web/S3_BUCKET":                         "secret-shadow-value",
		"backup-target/bkt_1/access_key_id":     "AKIA_REAL",
		"backup-target/bkt_1/secret_access_key": "sk-real-secret",
	})
	desired := &store.DesiredService{
		Name:            "web",
		Env:             map[string]string{"S3_BUCKET": "operator-typo-value"},
		SecretEnv:       []store.SecretEnvRef{{Name: "S3_BUCKET"}},
		StorageTargetID: "bkt_1",
	}
	c := New("web", &fakeStore{}, newFakeRuntime(0), WithStorageTargets(storageStore), WithSecretResolver(secretResolver))

	got, err := c.resolveEnv(context.Background(), desired)
	if err != nil {
		t.Fatalf("resolveEnv() error = %v", err)
	}
	if got["S3_BUCKET"] != "real-bucket" {
		t.Errorf("resolveEnv()[S3_BUCKET] = %q, want the storage target's own value (real-bucket) to win over both the literal and the secret", got["S3_BUCKET"])
	}
}

// fakeProjectEnvStore is a hand-written fake for ProjectEnvStore, same
// pattern as fakeStorageTargetStore above.
type fakeProjectEnvStore struct {
	vars  map[string]map[string]string
	err   error
	calls int
}

func (f *fakeProjectEnvStore) ListProjectEnvVars(_ context.Context, projectID string) (map[string]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.vars[projectID], nil
}

// TestController_Reconcile_NoTierID_EnvStoreNeverConsulted covers all
// three tiers (WithProjectEnv, WithOrganizationEnv, WithEnvironmentEnv):
// a service with neither ProjectID nor EnvironmentID set must never look
// any of them up. The shared desired below leaves both fields empty, so
// every case's gate condition (ProjectID == "" for the first two,
// EnvironmentID == "" for the third) holds at once.
func TestController_Reconcile_NoTierID_EnvStoreNeverConsulted(t *testing.T) {
	tests := []struct {
		name    string
		options func(projectEnv *fakeProjectEnvStore, orgEnv *fakeOrganizationEnvStore, environmentEnv *fakeEnvironmentEnvLister) []Option
		calls   func(projectEnv *fakeProjectEnvStore, orgEnv *fakeOrganizationEnvStore, environmentEnv *fakeEnvironmentEnvLister) int
	}{
		{
			name: "ProjectEnv",
			options: func(p *fakeProjectEnvStore, _ *fakeOrganizationEnvStore, _ *fakeEnvironmentEnvLister) []Option {
				return []Option{WithProjectEnv(p)}
			},
			calls: func(p *fakeProjectEnvStore, _ *fakeOrganizationEnvStore, _ *fakeEnvironmentEnvLister) int {
				return p.calls
			},
		},
		{
			name: "OrganizationEnv",
			options: func(_ *fakeProjectEnvStore, o *fakeOrganizationEnvStore, _ *fakeEnvironmentEnvLister) []Option {
				return []Option{WithOrganizationEnv(o)}
			},
			calls: func(_ *fakeProjectEnvStore, o *fakeOrganizationEnvStore, _ *fakeEnvironmentEnvLister) int {
				return o.calls
			},
		},
		{
			name: "EnvironmentEnv",
			options: func(_ *fakeProjectEnvStore, _ *fakeOrganizationEnvStore, e *fakeEnvironmentEnvLister) []Option {
				return []Option{WithEnvironmentEnv(e)}
			},
			calls: func(_ *fakeProjectEnvStore, _ *fakeOrganizationEnvStore, e *fakeEnvironmentEnvLister) int {
				return e.calls
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := newFakeRuntime(0)
			projectEnv := &fakeProjectEnvStore{}
			orgEnv := &fakeOrganizationEnvStore{}
			environmentEnv := &fakeEnvironmentEnvLister{}
			desired := &store.DesiredService{
				Name: "web", Image: "img:v1", Port: 80,
				Env: map[string]string{"NODE_ENV": "production"},
			}
			c := New("web", &fakeStore{svc: desired}, rt, tt.options(projectEnv, orgEnv, environmentEnv)...)

			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			if got := tt.calls(projectEnv, orgEnv, environmentEnv); got != 0 {
				t.Errorf("calls = %d, want 0: a service with no ProjectID/EnvironmentID must never look one up", got)
			}
		})
	}
}

// TestController_Reconcile_ProjectID_NoEnvStoresConfigured_SkippedNotFailed
// covers the case neither WithProjectEnv nor WithOrganizationEnv is
// configured at all: unlike SecretEnv/StorageTargetID, a ProjectID with
// no env store configured is not a failure, a project (and its
// organization) are purely organizational labels, see WithProjectEnv's
// own doc comment.
func TestController_Reconcile_ProjectID_NoEnvStoresConfigured_SkippedNotFailed(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Env:       map[string]string{"NODE_ENV": "production"},
		ProjectID: "proj_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}
	if got := rt.lastCreateEnv["NODE_ENV"]; got != "production" {
		t.Errorf("container env NODE_ENV = %q, want the literal value preserved", got)
	}
}

func TestController_Reconcile_ProjectEnv_MergedAsBaseLayer(t *testing.T) {
	rt := newFakeRuntime(0)
	projectEnv := &fakeProjectEnvStore{vars: map[string]map[string]string{
		"proj_1": {"LOG_LEVEL": "info", "NODE_ENV": "development"},
	}}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Env:       map[string]string{"NODE_ENV": "production"},
		ProjectID: "proj_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithProjectEnv(projectEnv))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateEnv["LOG_LEVEL"]; got != "info" {
		t.Errorf("container env LOG_LEVEL = %q, want the project default (info)", got)
	}
	if got := rt.lastCreateEnv["NODE_ENV"]; got != "production" {
		t.Errorf("container env NODE_ENV = %q, want the service's own literal (production) to win over the project default", got)
	}
}

func TestController_Reconcile_EnvironmentEnv_MergedAboveProjectLayer(t *testing.T) {
	rt := newFakeRuntime(0)
	projectEnv := &fakeProjectEnvStore{vars: map[string]map[string]string{
		"proj_1": {"LOG_LEVEL": "info", "REGION": "us-east-1"},
	}}
	environmentEnv := &fakeEnvironmentEnvLister{vars: map[string]map[string]string{
		"env_1": {"LOG_LEVEL": "debug"},
	}}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Env:           map[string]string{"NODE_ENV": "production"},
		ProjectID:     "proj_1",
		EnvironmentID: "env_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithProjectEnv(projectEnv), WithEnvironmentEnv(environmentEnv))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateEnv["REGION"]; got != "us-east-1" {
		t.Errorf("container env REGION = %q, want the project default (us-east-1), nothing overrides it", got)
	}
	if got := rt.lastCreateEnv["LOG_LEVEL"]; got != "debug" {
		t.Errorf("container env LOG_LEVEL = %q, want the environment default (debug) to win over the project default (info)", got)
	}
	if got := rt.lastCreateEnv["NODE_ENV"]; got != "production" {
		t.Errorf("container env NODE_ENV = %q, want the service's own literal (production) to win over the environment default", got)
	}
}

// fakeOrganizationEnvStore is a hand-written fake for OrganizationEnvStore,
// same pattern as fakeProjectEnvStore above: keyed directly by projectID,
// standing in for the real store's projects.org_id join.
type fakeOrganizationEnvStore struct {
	vars  map[string]map[string]string
	err   error
	calls int
}

func (f *fakeOrganizationEnvStore) ListOrganizationEnvVarsForProject(_ context.Context, projectID string) (map[string]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.vars[projectID], nil
}

// fakeEnvironmentEnvLister is a hand-written fake for EnvironmentEnvLister,
// same pattern as fakeProjectEnvStore above, but keyed directly by
// environmentID: unlike fakeOrganizationEnvStore, no join is needed since
// EnvironmentID already lives directly on DesiredService.
type fakeEnvironmentEnvLister struct {
	vars  map[string]map[string]string
	err   error
	calls int
}

func (f *fakeEnvironmentEnvLister) ListEnvironmentEnvVars(_ context.Context, environmentID string) (map[string]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.vars[environmentID], nil
}

// TestController_Reconcile_OrgEnv_MergedBelowProjectLayer pins down the
// full four-tier precedence in one shot: org default, overridden by
// project default, overridden by the environment default, overridden by
// the service's own literal.
func TestController_Reconcile_OrgEnv_MergedBelowProjectLayer(t *testing.T) {
	rt := newFakeRuntime(0)
	orgEnv := &fakeOrganizationEnvStore{vars: map[string]map[string]string{
		"proj_1": {"LOG_LEVEL": "debug", "REGION": "us-east-1", "NODE_ENV": "test"},
	}}
	projectEnv := &fakeProjectEnvStore{vars: map[string]map[string]string{
		"proj_1": {"LOG_LEVEL": "info", "NODE_ENV": "development", "TIER": "project"},
	}}
	environmentEnv := &fakeEnvironmentEnvLister{vars: map[string]map[string]string{
		"env_1": {"LOG_LEVEL": "warn", "TIER": "environment"},
	}}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Env:           map[string]string{"NODE_ENV": "production"},
		ProjectID:     "proj_1",
		EnvironmentID: "env_1",
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithOrganizationEnv(orgEnv), WithProjectEnv(projectEnv), WithEnvironmentEnv(environmentEnv))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateEnv["REGION"]; got != "us-east-1" {
		t.Errorf("container env REGION = %q, want the organization default (us-east-1), nothing overrides it", got)
	}
	if got := rt.lastCreateEnv["TIER"]; got != "environment" {
		t.Errorf("container env TIER = %q, want the environment default (environment) to win over the project default", got)
	}
	if got := rt.lastCreateEnv["LOG_LEVEL"]; got != "warn" {
		t.Errorf("container env LOG_LEVEL = %q, want the environment default (warn) to win over both the project (info) and organization (debug) defaults", got)
	}
	if got := rt.lastCreateEnv["NODE_ENV"]; got != "production" {
		t.Errorf("container env NODE_ENV = %q, want the service's own literal (production) to win over every default", got)
	}
}

// TestController_Reconcile_EnvStore_ResolverErrorPropagates covers all
// three tiers: a store lookup failure must propagate as a real Reconcile
// error, not be swallowed.
func TestController_Reconcile_EnvStore_ResolverErrorPropagates(t *testing.T) {
	tests := []struct {
		name    string
		options func(projectEnv *fakeProjectEnvStore, orgEnv *fakeOrganizationEnvStore, environmentEnv *fakeEnvironmentEnvLister) []Option
	}{
		{
			name: "ProjectEnv",
			options: func(p *fakeProjectEnvStore, _ *fakeOrganizationEnvStore, _ *fakeEnvironmentEnvLister) []Option {
				return []Option{WithProjectEnv(p)}
			},
		},
		{
			name: "OrganizationEnv",
			options: func(_ *fakeProjectEnvStore, o *fakeOrganizationEnvStore, _ *fakeEnvironmentEnvLister) []Option {
				return []Option{WithOrganizationEnv(o)}
			},
		},
		{
			name: "EnvironmentEnv",
			options: func(_ *fakeProjectEnvStore, _ *fakeOrganizationEnvStore, e *fakeEnvironmentEnvLister) []Option {
				return []Option{WithEnvironmentEnv(e)}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := newFakeRuntime(0)
			projectEnv := &fakeProjectEnvStore{err: errors.New("db unavailable")}
			orgEnv := &fakeOrganizationEnvStore{err: errors.New("db unavailable")}
			environmentEnv := &fakeEnvironmentEnvLister{err: errors.New("db unavailable")}
			desired := &store.DesiredService{
				Name: "web", Image: "img:v1", Port: 80,
				ProjectID:     "proj_1",
				EnvironmentID: "env_1",
			}
			c := New("web", &fakeStore{svc: desired}, rt, tt.options(projectEnv, orgEnv, environmentEnv)...)

			result, err := c.Reconcile(context.Background())
			if err == nil {
				t.Fatal("Reconcile() error = nil, want the env lookup failure to propagate")
			}
			cond := conditionOf(t, result)
			if cond.Status != reconcile.ConditionFalse {
				t.Errorf("condition = %+v, want Status=False", cond)
			}
			if rt.createCalls != 0 {
				t.Errorf("createCalls = %d, want 0", rt.createCalls)
			}
		})
	}
}

// fakeDeployRecorder is a hand-written fake for DeployRecorder, same
// pattern as fakeSecretResolver above.
type fakeDeployRecorder struct {
	err             error
	calls           int
	lastServiceName string
}

func (f *fakeDeployRecorder) RecordDeploy(_ context.Context, serviceName string, _ time.Time) error {
	f.calls++
	f.lastServiceName = serviceName
	return f.err
}

func TestController_Reconcile_FreshDeploy_RecordsDeployMetric(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	recorder := &fakeDeployRecorder{}
	c := New("web", &fakeStore{svc: desired}, rt, WithDeployRecorder(recorder))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if recorder.calls != 1 {
		t.Fatalf("RecordDeploy called %d times, want 1", recorder.calls)
	}
	if recorder.lastServiceName != "web" {
		t.Errorf("recorded service = %q, want web", recorder.lastServiceName)
	}
}

func TestController_Reconcile_AlreadyRunning_DoesNotRecordDeployMetric(t *testing.T) {
	// A no-op reconcile tick must never count as a deploy: RecordDeploy
	// firing here would make every resync interval look like a fresh
	// deploy, destroying the whole point of the metric.
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, true)
	recorder := &fakeDeployRecorder{}

	c := New("web", &fakeStore{svc: desired}, rt, WithDeployRecorder(recorder))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if recorder.calls != 0 {
		t.Errorf("RecordDeploy called %d times, want 0 (already converged, not a deploy)", recorder.calls)
	}
}

func TestController_Reconcile_NoRecorderConfigured_StillSucceeds(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt) // no WithDeployRecorder

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: no recorder configured is a valid default", err)
	}
}

func TestController_Reconcile_DeployRecorderError_SurfacesButStaysReady(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	recorder := &fakeDeployRecorder{err: errors.New("telemetry store unavailable")}
	c := New("web", &fakeStore{svc: desired}, rt, WithDeployRecorder(recorder))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the recorder's error to surface (for the engine to log)")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition.Status = %v, want True: the container really is deployed and running, a metrics-recording failure doesn't undo that", cond.Status)
	}
	if cond.Reason != "DeployedMetricRecordFailed" {
		t.Errorf("condition.Reason = %q, want DeployedMetricRecordFailed", cond.Reason)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1: the deploy itself must still have happened", rt.createCalls)
	}
}

func TestController_Name(t *testing.T) {
	c := New("web", &fakeStore{}, newFakeRuntime(0))
	if got, want := c.Name(), "application/web"; got != want {
		t.Errorf("Name() = %q, want %q", got, want)
	}
}

func TestWithHTTPClient(t *testing.T) {
	custom := &http.Client{Timeout: 42 * time.Second}
	c := New("web", &fakeStore{}, newFakeRuntime(0), WithHTTPClient(custom))
	if c.httpClient != custom {
		t.Error("WithHTTPClient did not override the default client")
	}
}

// TestEffectiveReadyBudget_NoHealthConfigured_UsesDefault is the
// regression-safety proof that every service which never sets
// health.readyTimeout keeps today's exact behavior: defaultReadyBudget
// (60s) applies, not some accidentally-zeroed value. A direct check on
// effectiveReadyBudget rather than a full Reconcile, since actually
// waiting out 60s in a test would be its own problem.
func TestEffectiveReadyBudget_NoHealthConfigured_UsesDefault(t *testing.T) {
	c := New("web", &fakeStore{}, newFakeRuntime(0)) // no WithReadyBudget: defaultReadyBudget applies
	desired := &store.DesiredService{Name: "web"}
	if got := c.effectiveReadyBudget(desired); got != defaultReadyBudget {
		t.Errorf("effectiveReadyBudget() = %v, want defaultReadyBudget (%v)", got, defaultReadyBudget)
	}
}

// TestEffectiveReadyBudget_ReadyTimeoutUnset_UsesControllerBudget proves
// an explicitly-configured store.ServiceHealth with ReadyTimeout left at
// its zero value still falls back to the controller's own readyBudget
// (WithReadyBudget's value here), the same "unset means default" contract
// as the no-Health case above.
func TestEffectiveReadyBudget_ReadyTimeoutUnset_UsesControllerBudget(t *testing.T) {
	c := New("web", &fakeStore{}, newFakeRuntime(0), WithReadyBudget(42*time.Second))
	desired := &store.DesiredService{Name: "web", Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz"}}}
	if got := c.effectiveReadyBudget(desired); got != 42*time.Second {
		t.Errorf("effectiveReadyBudget() = %v, want the controller's own readyBudget (42s)", got)
	}
}

// TestEffectiveReadyBudget_ReadyTimeoutSet_TakesPrecedence proves the
// per-service override wins over whatever readyBudget the controller was
// constructed with, the core behavior this field exists for.
func TestEffectiveReadyBudget_ReadyTimeoutSet_TakesPrecedence(t *testing.T) {
	c := New("web", &fakeStore{}, newFakeRuntime(0), WithReadyBudget(2*time.Second))
	desired := &store.DesiredService{Name: "web", Health: &store.ServiceHealth{ReadyTimeout: 90 * time.Second}}
	if got := c.effectiveReadyBudget(desired); got != 90*time.Second {
		t.Errorf("effectiveReadyBudget() = %v, want the per-service override (90s)", got)
	}
}

func TestContainerName_DeterministicPerImage(t *testing.T) {
	a1 := ContainerName("web", "img:v1", "")
	a2 := ContainerName("web", "img:v1", "")
	b := ContainerName("web", "img:v2", "")

	if a1 != a2 {
		t.Errorf("ContainerName is not deterministic: %q != %q for the same inputs", a1, a2)
	}
	if a1 == b {
		t.Errorf("ContainerName collided for different images: %q", a1)
	}
	if !strings.HasPrefix(a1, "web-") {
		t.Errorf("ContainerName(%q) = %q, want it prefixed with the service name", "web", a1)
	}
}

func TestContainerName_EmptyNonce_IsAGoldenValue_NeverChanges(t *testing.T) {
	// The exact regression this task's own migration comment (0019_restart_nonce.sql)
	// promises: "every pre-existing, never-restarted service keeps the
	// exact container name it already has on upgrade". This is checked
	// against a literal golden string, not just "equals some other call
	// with the same inputs", because the whole point is that adding
	// restartNonce as a parameter must not have changed the hash function
	// itself for the empty-nonce case; a test that only compared two
	// fresh calls to each other would pass even if both had silently
	// drifted from what a real, already-running container was named
	// before this parameter existed.
	got := ContainerName("web", "img:v1", "")
	const want = "web-" + "5222ac0e" // sha256("img:v1")[:8], unchanged by this task
	if got != want {
		t.Errorf("ContainerName(\"web\", \"img:v1\", \"\") = %q, want golden value %q (an empty nonce must hash identically to before restartNonce existed)", got, want)
	}
}

func TestContainerName_NonEmptyNonce_ProducesADifferentName(t *testing.T) {
	same := ContainerName("web", "img:v1", "")
	nonce1 := ContainerName("web", "img:v1", "restart-nonce-1")
	nonce2 := ContainerName("web", "img:v1", "restart-nonce-2")

	if nonce1 == same {
		t.Errorf("a non-empty nonce produced the same name as no nonce at all: %q", nonce1)
	}
	if nonce1 == nonce2 {
		t.Errorf("two different nonces collided: %q", nonce1)
	}
	// Determinism must hold for a non-empty nonce too, the same as it
	// does for image alone (TestContainerName_DeterministicPerImage).
	if again := ContainerName("web", "img:v1", "restart-nonce-1"); again != nonce1 {
		t.Errorf("ContainerName is not deterministic for the same nonce: %q != %q", again, nonce1)
	}
}

func TestReplicaContainerName_Replica0MatchesContainerName(t *testing.T) {
	got := replicaContainerName("web", "img:v1", "", 0)
	want := ContainerName("web", "img:v1", "")
	if got != want {
		t.Errorf("replicaContainerName(_, _, 0) = %q, want exactly ContainerName's own output %q (backward compatibility for every existing single-replica service and internal/reconcile/ingress's own call to the exported ContainerName)", got, want)
	}
}

func TestReplicaContainerName_NonZeroIndexIsDistinctAndDeterministic(t *testing.T) {
	r0 := replicaContainerName("web", "img:v1", "", 0)
	r1 := replicaContainerName("web", "img:v1", "", 1)
	r1Again := replicaContainerName("web", "img:v1", "", 1)
	r2 := replicaContainerName("web", "img:v1", "", 2)

	if r1 == r0 {
		t.Errorf("replica 1's name must differ from replica 0's, got %q for both", r1)
	}
	if r1 != r1Again {
		t.Errorf("replicaContainerName is not deterministic for the same index: %q != %q", r1, r1Again)
	}
	if r1 == r2 {
		t.Errorf("replica 1 and replica 2 collided: %q", r1)
	}
}

func TestOwnsContainer_RecognizesReplicaSuffix(t *testing.T) {
	base := ContainerName("web", "img:v1", "") // e.g. "web-abcd1234"
	r1 := replicaContainerName("web", "img:v1", "", 1)
	r12 := replicaContainerName("web", "img:v1", "", 12)

	for _, name := range []string{base, r1, r12} {
		if !ownsContainer("web", name) {
			t.Errorf("ownsContainer(%q) = false, want true", name)
		}
	}
	if ownsContainer("web", base+"-rabc") {
		t.Error("ownsContainer accepted a non-numeric replica suffix")
	}
	if ownsContainer("web", base+"-r") {
		t.Error("ownsContainer accepted an empty replica index")
	}
	if ownsContainer("web-worker", base) {
		t.Error("ownsContainer matched a differently-named service's container (the hyphen-prefix collision this check exists to prevent)")
	}
}

func TestController_Reconcile_Replicas_FreshDeploy_CreatesAllAndKeepsAllRunning(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: store.DefaultDeployStrategy, Replicas: 3}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.createCalls != 3 {
		t.Errorf("createCalls = %d, want 3 (one per replica)", rt.createCalls)
	}
	if rt.count() != 3 {
		t.Errorf("container count = %d, want 3", rt.count())
	}
	for i := 0; i < 3; i++ {
		want := replicaContainerName("web", "img:v1", "", i)
		found := false
		for _, name := range rt.names() {
			if name == want {
				found = true
			}
		}
		if !found {
			t.Errorf("replica %d container %q not found among %v", i, want, rt.names())
		}
	}
}

func TestController_Reconcile_Replicas_AlreadyRunning_NoOp(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: store.DefaultDeployStrategy, Replicas: 3}
	for i := 0; i < 3; i++ {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (already converged, must be a no-op)", rt.createCalls)
	}
}

func TestController_Reconcile_Replicas_ScaleDown_RemovesExcessEvenOnCurrentImage(t *testing.T) {
	// The scale-down case that isn't just "old image is stale": replica 2
	// runs the exact same, current image as replicas 0 and 1, but the
	// desired replica count dropped to 2, so it must still be removed.
	// staleContainers has no notion of "image is current", only "is this
	// name in the keep set", which is exactly what makes this case work.
	rt := newFakeRuntime(0)
	for i := 0; i < 3; i++ {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: store.DefaultDeployStrategy, Replicas: 2}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Fatalf("condition = %+v, want Status=True", cond)
	}
	if rt.count() != 2 {
		t.Errorf("container count = %d, want 2 (replica 2 must be removed as excess)", rt.count())
	}
	if _, ok := rt.containers[replicaContainerName("web", "img:v1", "", 2)]; ok {
		t.Error("excess replica 2 is still present, want it removed")
	}
}

func TestController_Reconcile_Recreate_FreshDeploy(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: store.DefaultDeployStrategy, Replicas: store.DefaultReplicas}
	desired.Strategy = "recreate"
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
}

func TestController_Reconcile_Recreate_AlreadyConverged_NeverStopsAnything(t *testing.T) {
	// The load-bearing idempotency case: reconcileRecreate's own doc
	// comment names this as the exact bug a naive
	// "always stop everything, then start everything" implementation
	// would have. A resync tick against an already-converged service
	// must not stop or remove a single container.
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, true)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: "recreate", Replicas: store.DefaultReplicas}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
	if rt.removeCalls != 0 {
		t.Errorf("removeCalls = %d, want 0 (must never stop/remove an already-converged container)", rt.removeCalls)
	}
}

func TestController_Reconcile_Recreate_Redeploy_NoOverlapBetweenOldAndNew(t *testing.T) {
	// recreate's defining property versus blue-green: the old container
	// is gone before the new one is created, never coexisting even
	// briefly. Proven here by asserting exactly one container exists
	// throughout (the fake is synchronous, so this test can't observe an
	// instant of true overlap directly, but it can and does assert the
	// old name is gone and the new name is the only one present
	// afterward, which blue-green's own redeploy test already
	// distinguishes by contrast).
	rt := newFakeRuntime(0)
	oldTarget := ContainerName("web", "img:v1", "")
	rt.seed(oldTarget, true)
	desired := &store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Strategy: "recreate", Replicas: store.DefaultReplicas}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.count() != 1 {
		t.Fatalf("container count = %d, want exactly 1", rt.count())
	}
	newTarget := ContainerName("web", "img:v2", "")
	if _, ok := rt.containers[newTarget]; !ok {
		t.Errorf("new-image container %q not found among %v", newTarget, rt.names())
	}
	if _, ok := rt.containers[oldTarget]; ok {
		t.Error("old-image container is still present, want it removed before the new one was created")
	}
}

func TestController_Reconcile_Recreate_CreateFailsAfterCleanup_HalfSucceeded(t *testing.T) {
	// The half-succeeded case this project's own testing standard calls
	// for: recreate has already torn down the old container (a real,
	// intentional consequence of this strategy, not a bug) by the time
	// creating the replacement fails. The next reconcile pass retries
	// create from a clean slate (nothing stale left to confuse it),
	// which is the correct, safe way to fail partway through this
	// specific strategy, but it must be a real, visible CreateFailed
	// condition, not a silently-swallowed error.
	rt := newFakeRuntime(0)
	oldTarget := ContainerName("web", "img:v1", "")
	rt.seed(oldTarget, true)
	desired := &store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Strategy: "recreate", Replicas: store.DefaultReplicas}
	rt.createErr = errors.New("boom")

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a create failure")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CreateFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=CreateFailed", cond)
	}
	if _, ok := rt.containers[oldTarget]; ok {
		t.Error("old container is still present; recreate's own doc comment says cleanup happens before create is attempted")
	}
	if rt.count() != 0 {
		t.Errorf("container count = %d, want 0 (old removed, new failed to create)", rt.count())
	}
}

func TestController_Reconcile_Recreate_FailedNewImage_RollbackConverges(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.seed(ContainerName("web", "img:v1", ""), true)
	desired := &store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Strategy: "recreate", Replicas: store.DefaultReplicas}
	rt.createErr = errors.New("boom")

	c := New("web", &fakeStore{svc: desired}, rt)
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the new image to fail")
	}

	rt.createErr = nil
	desired.Image = "img:v1"
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("rollback Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue {
		t.Fatalf("condition = %+v, want Ready after rolling back", cond)
	}
	if _, ok := rt.containers[ContainerName("web", "img:v1", "")]; !ok || rt.count() != 1 {
		t.Errorf("containers = %v, want only the rolled back v1", rt.names())
	}
}

func TestController_Reconcile_Recreate_SameNonce_AlreadyConverged(t *testing.T) {
	// The idempotency counterpart to the "different nonce forces
	// recreate" tests below: two reconcile passes with the SAME
	// RestartNonce (a resync tick, not a fresh restart request) must
	// stay a genuine no-op, the same guarantee
	// TestController_Reconcile_Recreate_AlreadyConverged_NeverStopsAnything
	// already proves for an ordinary redeploy.
	rt := newFakeRuntime(0)
	target := ContainerName("web", "img:v1", "restart-nonce-1")
	rt.seed(target, true)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: "recreate", Replicas: store.DefaultReplicas, RestartNonce: "restart-nonce-1"}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 || rt.removeCalls != 0 {
		t.Errorf("createCalls = %d, removeCalls = %d, want 0/0 (an unchanged nonce is not a restart request)", rt.createCalls, rt.removeCalls)
	}
}

func TestController_Reconcile_Recreate_RestartNonceChanged_ForcesRecreate(t *testing.T) {
	// The actual restart mechanism this task exists to add: a service
	// whose image never changed, but whose RestartNonce did (what
	// store.RestartService does), must not be treated as already
	// converged. This is the real regression the whole feature guards
	// against: before RestartNonce fed into ContainerName, re-saving the
	// exact same image was a genuine no-op, so there was no way to force
	// a restart at all.
	rt := newFakeRuntime(0)
	oldTarget := ContainerName("web", "img:v1", "restart-nonce-1")
	rt.seed(oldTarget, true)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: "recreate", Replicas: store.DefaultReplicas, RestartNonce: "restart-nonce-2"}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	newTarget := ContainerName("web", "img:v1", "restart-nonce-2")
	if _, ok := rt.containers[newTarget]; !ok {
		t.Errorf("post-restart container %q not found among %v", newTarget, rt.names())
	}
	if _, ok := rt.containers[oldTarget]; ok {
		t.Error("pre-restart container is still present, want it removed")
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1 (a restart creates exactly one fresh container)", rt.createCalls)
	}
}

func TestController_Reconcile_BlueGreen_RestartNonceChanged_ForcesRecreate(t *testing.T) {
	// Same restart mechanism, proven against blue-green (the default
	// strategy, and the one most apps run under), mirroring
	// TestController_Reconcile_Redeploy_CleansUpOldContainer's own shape
	// for an image change: the new container is created and proven
	// healthy before the old one is removed, the same safety property a
	// restart gets for free by reusing this existing cutover logic
	// rather than a bespoke restart code path.
	srv := alwaysHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	oldTarget := ContainerName("web", "img:v1", "restart-nonce-1")
	rt.seed(oldTarget, true)

	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80, RestartNonce: "restart-nonce-2",
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 200 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}

	newTarget := ContainerName("web", "img:v1", "restart-nonce-2")
	names := rt.names()
	if len(names) != 1 || names[0] != newTarget {
		t.Errorf("containers after restart = %v, want exactly [%s] (old removed only after new is healthy)", names, newTarget)
	}
}

func TestController_Reconcile_Rolling_FreshDeploy_CreatesAllReplicas(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: "rolling", Replicas: 3}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.createCalls != 3 || rt.count() != 3 {
		t.Errorf("createCalls = %d, count = %d, want 3 and 3 (one per replica, nothing to retire on a first deploy)", rt.createCalls, rt.count())
	}
}

func TestController_Reconcile_Rolling_AlreadyConverged_NoOp(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: "rolling", Replicas: 2}
	for i := 0; i < 2; i++ {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 || rt.removeCalls != 0 {
		t.Errorf("createCalls = %d, removeCalls = %d, want 0 and 0 (already converged, must be a no-op)", rt.createCalls, rt.removeCalls)
	}
}

func TestController_Reconcile_Rolling_ScaleDown_RemovesExcess(t *testing.T) {
	// Same scenario as the blue-green equivalent above: replica 2 runs
	// the exact same, current image as 0 and 1, but the desired count
	// dropped to 2. Rolling's per-step retirement never fires here (no
	// target is freshly deployed, image is unchanged), so this proves
	// the final removeStale sweep, not the per-step path, is what
	// catches a pure scale-down.
	rt := newFakeRuntime(0)
	for i := 0; i < 3; i++ {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: "rolling", Replicas: 2}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Fatalf("condition = %+v, want Status=True", cond)
	}
	if rt.count() != 2 {
		t.Errorf("container count = %d, want 2 (replica 2 must be removed as excess)", rt.count())
	}
}

func TestController_Reconcile_Rolling_ImageChange_InterleavesCreateAndRemove(t *testing.T) {
	// The behavior that actually distinguishes rolling from blue-green:
	// blue-green creates every new replica first and only removes old
	// ones once the whole new set is healthy (all creates, then all
	// removes). Rolling must retire the old replica it's replacing
	// immediately after each new one comes up, so callOrder should read
	// create, remove, create, remove, never create, create, remove,
	// remove.
	rt := newFakeRuntime(0)
	for i := 0; i < 2; i++ {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}
	desired := &store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Strategy: "rolling", Replicas: 2}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.createCalls != 2 || rt.removeCalls != 2 {
		t.Fatalf("createCalls = %d, removeCalls = %d, want 2 and 2", rt.createCalls, rt.removeCalls)
	}
	if len(rt.callOrder) != 4 {
		t.Fatalf("callOrder = %v, want 4 entries", rt.callOrder)
	}
	for i, kind := range []string{"create", "remove", "create", "remove"} {
		if !strings.HasPrefix(rt.callOrder[i], kind+":") {
			t.Errorf("callOrder[%d] = %q, want a %q call (want interleaved create/remove, not all creates then all removes)", i, rt.callOrder[i], kind)
		}
	}
	for i := 0; i < 2; i++ {
		want := replicaContainerName("web", "img:v2", "", i)
		if _, ok := rt.containers[want]; !ok {
			t.Errorf("replica %d container %q not found among %v", i, want, rt.names())
		}
	}
}

func TestController_Reconcile_Rolling_FirstReplicaReadinessFails_NoOldReplicaRemoved(t *testing.T) {
	// Rolling's core safety property, the same one blue-green already
	// has for its own single all-at-once cutover: an old replica is
	// never removed until its replacement is proven healthy. With a
	// readiness probe that never succeeds, target 0 never becomes
	// justDeployed+ready, so the per-step retirement never fires and
	// both original replicas must still be running afterward.
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	for i := 0; i < 2; i++ {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}
	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80, Strategy: "rolling", Replicas: 2,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(150*time.Millisecond))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want a readiness timeout error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "ReadinessFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=ReadinessFailed", cond)
	}
	if rt.removeCalls != 0 {
		t.Errorf("removeCalls = %d, want 0 (neither original replica may be removed before a replacement is healthy)", rt.removeCalls)
	}
	for i := 0; i < 2; i++ {
		old := replicaContainerName("web", "img:v1", "", i)
		if _, ok := rt.containers[old]; !ok {
			t.Errorf("original replica %d container %q was removed, want it still running", i, old)
		}
	}
}

// TestController_Reconcile_Rolling_PerStepRetirementFails_FinalSweepReportsIt
// is the half-succeeded case reconciler tests must cover for
// reconcileRolling's own new logic: its per-step retirement error is
// deliberately discarded (the container just stays stale for the final
// removeStale sweep to retry). With removeErr set for the whole pass,
// both the per-step attempt and the final sweep fail, so this proves
// the discard doesn't lose the failure entirely: it must still surface,
// exactly once, as the final sweep's own RunningStaleCleanupFailed
// condition, not silently disappear.
func TestController_Reconcile_Rolling_PerStepRetirementFails_FinalSweepReportsIt(t *testing.T) {
	rt := newFakeRuntime(0)
	for i := 0; i < 2; i++ {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}
	rt.removeErr = errors.New("permission denied")
	desired := &store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Strategy: "rolling", Replicas: 2}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the final sweep's cleanup error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "RunningStaleCleanupFailed" {
		t.Errorf("condition = %+v, want Status=True Reason=RunningStaleCleanupFailed (a stuck old container is a lesser problem than the new set failing to deploy)", cond)
	}
	// Both new replicas must still deploy successfully: a stale-container
	// cleanup failure must never block the actual rollout from
	// completing, matching reconcileBlueGreen's own precedent.
	if rt.createCalls != 2 {
		t.Errorf("createCalls = %d, want 2 (cleanup failing must not stop the new replicas from being created)", rt.createCalls)
	}
	for i := 0; i < 2; i++ {
		old := replicaContainerName("web", "img:v1", "", i)
		if _, ok := rt.containers[old]; !ok {
			t.Errorf("original replica %d container %q was removed despite removeErr, want it still present", i, old)
		}
	}
}

// TestController_Reconcile_Rolling_StaysRunningAfterReadinessTimeout_ReProbedNotPromoted
// is the cross-pass half of rolling's safety property: a replacement
// whose readiness probe timed out on one pass, but that Docker still
// reports Running on the next, must be re-probed rather than trusted, so
// the old replica still serving traffic is never retired in favor of a
// container that never became ready.
func TestController_Reconcile_Rolling_StaysRunningAfterReadinessTimeout_ReProbedNotPromoted(t *testing.T) {
	srv := neverHealthy()
	defer srv.Close()

	rt := newFakeRuntime(serverPort(t, srv))
	old := replicaContainerName("web", "img:v1", "", 0)
	rt.seed(old, true)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80, Strategy: "rolling", Replicas: 1,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(150*time.Millisecond))

	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("first Reconcile() error = nil, want a readiness timeout error")
	}
	if rt.removeCalls != 0 {
		t.Fatalf("removeCalls after first pass = %d, want 0", rt.removeCalls)
	}

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("second Reconcile() error = nil, want the replacement's still-failing readiness surfaced")
	}
	assertConditionReasonFalse(t, result, "ReadinessFailed")
	if _, ok := rt.containers[old]; !ok {
		t.Error("old replica was removed on the second pass, want it still serving: its replacement has never passed a readiness probe")
	}
	if rt.removeCalls != 0 {
		t.Errorf("removeCalls after second pass = %d, want 0", rt.removeCalls)
	}
}

// TestController_Reconcile_RunningButNeverReady_ReProbedEveryPass is the
// cutover-safety property stated across passes rather than within one:
// a replica that has never passed a readiness probe must be probed again
// on every pass, and until it passes, the old container it is meant to
// replace stays put.
func TestController_Reconcile_RunningButNeverReady_ReProbedEveryPass(t *testing.T) {
	tests := []struct {
		name     string
		strategy string
	}{
		{name: "blue-green", strategy: "blue-green"},
		{name: "rolling", strategy: "rolling"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend := newLivenessBackend(t)
			backend.setStatus(http.StatusServiceUnavailable)

			rt := newFakeRuntime(backend.port(t))
			old := ContainerName("web", "img:v1", "")
			rt.seed(old, true)
			desired := &store.DesiredService{
				Name: "web", Image: "img:v2", Port: 80, Strategy: tt.strategy, Replicas: 1,
				Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/ready", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
			}
			c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(100*time.Millisecond))

			if _, err := c.Reconcile(context.Background()); err == nil {
				t.Fatal("first Reconcile() error = nil, want a readiness failure")
			}
			afterDeployPass := backend.callsFor("/ready")
			if afterDeployPass == 0 {
				t.Fatal("readiness requests on the deploy pass = 0, want at least one")
			}

			result, err := c.Reconcile(context.Background())
			if err == nil {
				t.Fatal("second Reconcile() error = nil, want the still-unready replica surfaced")
			}
			if got := backend.callsFor("/ready"); got <= afterDeployPass {
				t.Errorf("readiness requests after the second pass = %d, want more than the %d from the first: a replica that never became ready must be re-probed, not trusted because Docker reports it Running", got, afterDeployPass)
			}
			assertConditionReasonFalse(t, result, "ReadinessFailed")
			if _, ok := rt.containers[old]; !ok {
				t.Error("old container was removed, want it still serving until its replacement actually passes a probe")
			}
			if rt.removeCalls != 0 {
				t.Errorf("removeCalls = %d, want 0", rt.removeCalls)
			}
		})
	}
}

// TestController_Reconcile_RunningReplicaBecomesReadyOnLaterPass_CutsOver
// is the other half: re-probing must let a slow starter through, not
// wedge the deploy permanently once the first pass's probe has failed.
func TestController_Reconcile_RunningReplicaBecomesReadyOnLaterPass_CutsOver(t *testing.T) {
	backend := newLivenessBackend(t)
	backend.setStatus(http.StatusServiceUnavailable)

	rt := newFakeRuntime(backend.port(t))
	old := ContainerName("web", "img:v1", "")
	rt.seed(old, true)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/ready", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(100*time.Millisecond))

	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("first Reconcile() error = nil, want a readiness failure")
	}
	if _, ok := rt.containers[old]; !ok {
		t.Fatal("old container removed on the failing pass, want it still serving")
	}

	backend.setStatus(http.StatusOK)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("second Reconcile() error = %v, want nil once the replacement passes its probe", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want Status=True", cond)
	}
	want := ContainerName("web", "img:v2", "")
	names := rt.names()
	if len(names) != 1 || names[0] != want {
		t.Errorf("containers after cutover = %v, want exactly [%s] (old retired only once the replacement is proven ready)", names, want)
	}
}

// assertConditionReasonFalse asserts result's first condition is
// Status=False with the given Reason, the shape every re-probe test in
// this file that expects a failure checks.
func assertConditionReasonFalse(t *testing.T, result reconcile.Result, reason string) {
	t.Helper()
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != reason {
		t.Errorf("condition = %+v, want Status=False Reason=%s", cond, reason)
	}
}

// setupStalledReadinessReplacement deploys img:v2 over a running img:v1
// behind a readiness probe that always fails, so the first Reconcile
// leaves the replacement created but never ready: the shared starting
// point the OOM-kill and plain-exit re-probe tests both need before they
// set the replacement's own exit state and reconcile again.
func setupStalledReadinessReplacement(t *testing.T) (rt *fakeRuntime, c *Controller, old, replacement string) {
	t.Helper()
	srv := neverHealthy()
	t.Cleanup(srv.Close)

	rt = newFakeRuntime(serverPort(t, srv))
	old = ContainerName("web", "img:v1", "")
	rt.seed(old, true)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	c = New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(100*time.Millisecond))

	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("first Reconcile() error = nil, want a readiness timeout error")
	}
	return rt, c, old, ContainerName("web", "img:v2", "")
}

// TestController_Reconcile_RunningReplicaAlreadyOOMKilled_NotTreatedAsHealthy
// is this project's stated main risk in miniature: a readiness check
// that passes on a container which had already OOMed. InspectByName is
// backed by Docker's container list, which lags a real inspect, so
// "Running" alone is never evidence of health.
func TestController_Reconcile_RunningReplicaAlreadyOOMKilled_NotTreatedAsHealthy(t *testing.T) {
	rt, c, old, replacement := setupStalledReadinessReplacement(t)
	rt.setExitState(replacement, &docker.ExitState{Running: false, OOMKilled: true, ExitCode: 137})

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("second Reconcile() error = nil, want the OOM kill surfaced")
	}
	assertConditionReasonFalse(t, result, "OOMKilledDuringReadiness")
	if _, ok := rt.containers[old]; !ok {
		t.Error("old container was removed, want it still serving: its replacement had already been OOM-killed")
	}
}

// TestController_Reconcile_RunningReplicaExited_ReportsExitedDuringReadiness
// is the non-OOM sibling of the case above, keeping the two exit reasons
// distinguishable on a re-probe exactly as they already are on a fresh
// deploy's wait.
func TestController_Reconcile_RunningReplicaExited_ReportsExitedDuringReadiness(t *testing.T) {
	rt, c, _, replacement := setupStalledReadinessReplacement(t)
	rt.setExitState(replacement, &docker.ExitState{Running: false, OOMKilled: false, ExitCode: 1})

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("second Reconcile() error = nil, want the crash surfaced")
	}
	assertConditionReasonFalse(t, result, "ExitedDuringReadiness")
}

// TestController_Reconcile_RunningReplicaReady_NoReadinessConfig_NotProbed
// keeps the re-probe opt-in exactly like readiness itself: a service
// that declares no readiness block (or no port) must reach steady state
// without a single extra request, the same shape it had before the
// cross-pass check existed.
func TestController_Reconcile_RunningReplicaReady_NoReadinessConfig_NotProbed(t *testing.T) {
	backend := newLivenessBackend(t)
	backend.setStatus(http.StatusServiceUnavailable)

	rt := newFakeRuntime(backend.port(t))
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, true)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}

	c := New("web", &fakeStore{svc: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil (no readiness declared, nothing to verify)", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if got := backend.callsFor("/ready"); got != 0 {
		t.Errorf("readiness requests = %d, want 0", got)
	}
}

func TestController_Reconcile_Strategy_Unrecognized(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: "not-a-real-strategy", Replicas: store.DefaultReplicas}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StrategyUnrecognized" {
		t.Errorf("condition = %+v, want Status=False Reason=StrategyUnrecognized", cond)
	}
}

func TestController_Reconcile_EmptyStrategyAndZeroReplicas_DefaultsToBlueGreenSingleContainer(t *testing.T) {
	// A store.DesiredService{} constructed by hand (this package's own
	// tests before this change, and any future caller that bypasses
	// store.SaveDesiredService's own defaulting) must behave exactly
	// like today's single-container blue-green shape, per this
	// package's Reconcile's own doc comment on why this defaulting is
	// not redundant with the store layer's.
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80} // Strategy: "", Replicas: 0
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.count() != 1 {
		t.Errorf("container count = %d, want exactly 1 (Replicas: 0 must default to 1, not 0 replicas)", rt.count())
	}
	want := ContainerName("web", "img:v1", "")
	if _, ok := rt.containers[want]; !ok {
		t.Errorf("container %q not found, want the same name Strategy/Replicas being unset has always produced", want)
	}
}

func TestWithMeshDNSAddr_SetsContainerSpecDNS(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt, WithMeshDNSAddr("172.17.0.1"))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue {
		t.Fatalf("condition = %+v, want Status=True", cond)
	}
	want := []string{"172.17.0.1"}
	if got := rt.lastCreateSpec.DNS; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.DNS = %+v, want %+v", got, want)
	}
}

// TestWithMeshDNSAddr_NotConfigured_LeavesDNSNil is the regression-safety
// half of the mesh DNS test: without WithMeshDNSAddr (the default, and
// every service before this option existed), Create must never see a
// non-nil DNS field. This is the test that would actually fail if the
// wiring accidentally set DNS unconditionally instead of gating on
// meshDNSAddr being configured.
func TestWithMeshDNSAddr_NotConfigured_LeavesDNSNil(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt) // no WithMeshDNSAddr

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateSpec.DNS; got != nil {
		t.Errorf("created ContainerSpec.DNS = %+v, want nil", got)
	}
}

// TestController_Reconcile_CustomLabels_LandOnCreatedContainer proves
// store.DesiredService.Labels (internal/spec.Service.Labels' resolved
// storage form) actually reaches docker.Runtime.Create, the same
// "assert on the fake's recorded ContainerSpec" pattern
// TestWithMeshDNSAddr_SetsContainerSpecDNS already establishes for DNS.
func TestController_Reconcile_CustomLabels_LandOnCreatedContainer(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Labels: map[string]string{"team": "platform", "tier": "frontend"},
	}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue {
		t.Fatalf("condition = %+v, want Status=True", cond)
	}
	want := map[string]string{"team": "platform", "tier": "frontend", "platform-reserved.app": "web"}
	if got := rt.lastCreateSpec.Labels; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Labels = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_NoLabels_OnlyAppLabel is the
// regression-safety counterpart, same reasoning
// TestWithMeshDNSAddr_NotConfigured_LeavesDNSNil documents for DNS: every
// service before this field existed must keep producing a nil
// ContainerSpec.Labels, not an accidental empty-but-non-nil map that
// would change what a real docker.Client.Create sends the Engine API.
func TestController_Reconcile_NoLabels_OnlyAppLabel(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := map[string]string{"platform-reserved.app": "web"}
	if got := rt.lastCreateSpec.Labels; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Labels = %+v, want %+v", got, want)
	}
}

func TestController_Reconcile_Volumes_EnsuredAndMountedOnCreate(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Volumes: []store.ServiceVolume{
			{Name: "app-web-data", ContainerPath: "/var/lib/data"},
			{Name: "app-web-config", ContainerPath: "/etc/app"},
		},
	}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue {
		t.Fatalf("condition = %+v, want Status=True", cond)
	}

	wantEnsured := []string{"app-web-data", "app-web-config"}
	if !reflect.DeepEqual(rt.ensureVolumeCalls, wantEnsured) {
		t.Errorf("EnsureVolume calls = %v, want %v", rt.ensureVolumeCalls, wantEnsured)
	}
	wantMounts := []docker.VolumeMount{
		{Name: "app-web-data", ContainerPath: "/var/lib/data"},
		{Name: "app-web-config", ContainerPath: "/etc/app"},
	}
	if got := rt.lastCreateSpec.Volumes; !reflect.DeepEqual(got, wantMounts) {
		t.Errorf("created ContainerSpec.Volumes = %+v, want %+v", got, wantMounts)
	}
}

func TestController_Reconcile_Volumes_EnsureFails_CreateNeverCalled(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.ensureVolumeErr = errors.New("volume driver unavailable")
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Volumes: []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/var/lib/data"}},
	}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the volume ensure failure to propagate")
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionFalse {
		t.Errorf("condition = %+v, want Status=False", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: a container must never be created before its volumes exist", rt.createCalls)
	}
}

// TestController_Reconcile_BindMounts_MountedOnCreate is
// TestController_Reconcile_Volumes_EnsuredAndMountedOnCreate's bind-mount
// counterpart: unlike a named volume, a bind mount is a real host path
// that already exists, so there's no ensure step, only the direct
// ContainerSpec.BindMounts translation.
func TestController_Reconcile_BindMounts_MountedOnCreate(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		BindMounts: []store.ServiceBindMount{
			{HostPath: "/srv/web/uploads", ContainerPath: "/uploads"},
			{HostPath: "/srv/web/config", ContainerPath: "/config", ReadOnly: true},
		},
	}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue {
		t.Fatalf("condition = %+v, want Status=True", cond)
	}

	wantMounts := []docker.BindMount{
		{HostPath: "/srv/web/uploads", ContainerPath: "/uploads"},
		{HostPath: "/srv/web/config", ContainerPath: "/config", ReadOnly: true},
	}
	if got := rt.lastCreateSpec.BindMounts; !reflect.DeepEqual(got, wantMounts) {
		t.Errorf("created ContainerSpec.BindMounts = %+v, want %+v", got, wantMounts)
	}
}

// TestController_Reconcile_NoVolumes_LeavesContainerSpecVolumesNil is the
// regression-safety counterpart, same reasoning
// TestController_Reconcile_NoLabels_OnlyAppLabel gives
// for Labels: every service before this field existed must keep
// producing a nil ContainerSpec.Volumes.
func TestController_Reconcile_NoVolumes_LeavesContainerSpecVolumesNil(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateSpec.Volumes; got != nil {
		t.Errorf("created ContainerSpec.Volumes = %+v, want nil", got)
	}
	if rt.ensureVolumeCalls != nil {
		t.Errorf("EnsureVolume calls = %v, want none", rt.ensureVolumeCalls)
	}
	if got := rt.lastCreateSpec.BindMounts; got != nil {
		t.Errorf("created ContainerSpec.BindMounts = %+v, want nil", got)
	}
}

// TestController_Reconcile_PinnedHostPort_PassedToContainerSpec is the
// host-port-pinning counterpart to the volumes/labels regression tests
// above: a non-nil DesiredService.HostPort must reach the created
// container's own PortBinding.HostPort, not just its ContainerPort.
func TestController_Reconcile_PinnedHostPort_PassedToContainerSpec(t *testing.T) {
	rt := newFakeRuntime(8080)
	hostPort := 8080
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, HostPort: &hostPort}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := []docker.PortBinding{{ContainerPort: 80, HostPort: 8080, HostIP: "127.0.0.1"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_UnpinnedHostPort_LeavesZero is the regression-
// safety counterpart: a service with no HostPort set (the state every
// service had before this field existed) must keep producing HostPort 0,
// Docker's own "assign one" signal (internal/docker.PortBinding's own doc
// comment).
func TestController_Reconcile_UnpinnedHostPort_LeavesZero(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := []docker.PortBinding{{ContainerPort: 80, HostPort: 0, HostIP: "127.0.0.1"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_BindAddress_DefaultsToPrivate proves an
// empty DesiredService.BindAddress (the state every service persisted
// before this field existed) resolves to loopback-only, not Docker's own
// 0.0.0.0 default: the security gap this feature closes.
func TestController_Reconcile_BindAddress_DefaultsToPrivate(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := []docker.PortBinding{{ContainerPort: 80, HostIP: "127.0.0.1"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_BindAddress_PublicIsExplicitOptIn proves an
// explicit "public" BindAddress resolves to 0.0.0.0, the opt-in every
// interface exposure requires.
func TestController_Reconcile_BindAddress_PublicIsExplicitOptIn(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, BindAddress: "public"}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := []docker.PortBinding{{ContainerPort: 80, HostIP: "0.0.0.0"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_BindAddress_LiteralIPPassedThrough proves a
// literal IP (a specific host interface, or a future WireGuard mesh peer
// address) is passed straight through to Docker, not shorthand-only.
func TestController_Reconcile_BindAddress_LiteralIPPassedThrough(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, BindAddress: "10.0.0.5"}
	c := New("web", &fakeStore{svc: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := []docker.PortBinding{{ContainerPort: 80, HostIP: "10.0.0.5"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_BindAddress_InvalidFailsReconcile proves a
// malformed BindAddress (stored state corrupted some other way than
// through SaveDesiredService/the API, which both reject it before it
// ever reaches here) fails the reconcile with a NotReady condition
// rather than silently falling back to any particular interface.
func TestController_Reconcile_BindAddress_InvalidFailsReconcile(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, BindAddress: "not-a-value"}
	c := New("web", &fakeStore{svc: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error for an invalid bind address")
	}
	// Ready plus the always-appended EgressPolicyReady condition
	// (appendEgressCondition), not a single condition: only the first,
	// the one this test actually cares about, needs to be NotReady.
	if len(result.Conditions) == 0 || result.Conditions[0].Status != reconcile.ConditionFalse {
		t.Errorf("Conditions = %+v, want a NotReady Ready condition first", result.Conditions)
	}
}

// A pass that finishes after a newer deploy changed the desired state must
// not publish its verdict: the failure belongs to the old release, and a
// waiter on the new deploy would read it as that deploy's result.
func TestController_Reconcile_DesiredChangedMidPass_DropsStaleConditions(t *testing.T) {
	probe := &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}}
	tests := []struct {
		name      string
		next      store.DesiredService
		wantStale bool
	}{
		{"image changed", store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Health: probe}, true},
		{"restart nonce changed", store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Health: probe, RestartNonce: "n2"}, true},
		{"unchanged", store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Health: probe}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := neverHealthy()
			defer srv.Close()
			rt := newFakeRuntime(serverPort(t, srv))
			first := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Health: probe}
			next := tt.next
			c := New("web", &fakeStore{svc: first, afterFirst: &next}, rt, WithReadyBudget(150*time.Millisecond))

			result, err := c.Reconcile(context.Background())
			if tt.wantStale {
				if err != nil || len(result.Conditions) != 0 {
					t.Fatalf("Reconcile() = %+v, %v, want no conditions and no error for a stale pass", result, err)
				}
				return
			}
			if err == nil || len(result.Conditions) == 0 {
				t.Fatalf("Reconcile() = %+v, %v, want the readiness failure published", result, err)
			}
		})
	}
}

// A container created before the app label existed must not count as drifted.
func TestController_Reconcile_MissingAppLabelIsNotRecreated(t *testing.T) {
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	target := ContainerName("web", desired.Image, "")
	rt := newFakeRuntime(0)
	rt.seedLabeled(target, true, map[string]string{"platform-reserved.instance": "inst-a"})

	c := New("web", &fakeStore{svc: desired}, rt, WithInstanceID("inst-a"))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 for a running container lacking the app label", rt.createCalls)
	}
}

// An upgrade must not restart containers created before the incarnation label existed.
func TestController_Reconcile_MissingIncarnationLabelIsNotRecreated(t *testing.T) {
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Incarnation: "life-b"}
	target := ContainerName("web", desired.Image, "")
	rt := newFakeRuntime(0)
	rt.seedLabeled(target, true, map[string]string{"platform-reserved.app": "web"})

	c := New("web", &fakeStore{svc: desired}, rt)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 0 || rt.removeCalls != 0 {
		t.Errorf("createCalls=%d removeCalls=%d, want 0 for a container lacking the incarnation label", rt.createCalls, rt.removeCalls)
	}
}

func TestController_Reconcile_MatchingIncarnationIsKept(t *testing.T) {
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Incarnation: "life-b"}
	rt := newFakeRuntime(0)
	rt.seedLabeled(ContainerName("web", desired.Image, ""), true, map[string]string{"platform-reserved.incarnation": "life-b"})

	if _, err := New("web", &fakeStore{svc: desired}, rt).Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 0 || rt.removeCalls != 0 {
		t.Errorf("createCalls=%d removeCalls=%d, want 0", rt.createCalls, rt.removeCalls)
	}
}

func TestController_Reconcile_OtherIncarnationIsReplaced(t *testing.T) {
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Incarnation: "life-b", Env: map[string]string{"TOKEN": "new"}}
	rt := newFakeRuntime(0)
	rt.seedLabeled(ContainerName("web", desired.Image, ""), true, map[string]string{"platform-reserved.incarnation": "life-a"})

	if _, err := New("web", &fakeStore{svc: desired}, rt).Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 1 || rt.lastCreateEnv["TOKEN"] != "new" {
		t.Errorf("createCalls=%d env=%v, want one fresh container", rt.createCalls, rt.lastCreateEnv)
	}
	if got := rt.lastCreateSpec.Labels["platform-reserved.incarnation"]; got != "life-b" {
		t.Errorf("incarnation label = %q, want life-b", got)
	}
}

// A template's private publish of 25565 must not hold the host port a
// stream listens on, and a settled pass must not recreate the container.
func TestController_Reconcile_StreamOnPrivatePublishedPort_UsesEphemeralBinding(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "mc", Image: "img:v1", PublishedPorts: []store.PublishedPort{
		{ContainerPort: 25565, HostPort: 25565, Protocol: store.PortProtocolTCP, Bind: "private"},
	}}
	c := New("mc", &fakeStore{svc: desired, streams: []store.AppStream{
		{ID: "stream_a", ServiceName: "mc", ContainerPort: 25565, HostPort: 25565, Protocol: store.AppStreamProtocolTCP},
	}}, rt)

	for i := 0; i < 3; i++ {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
	}
	for _, p := range rt.lastCreateSpec.Ports {
		if p.HostPort == 25565 {
			t.Errorf("a binding still holds host port 25565: %+v", rt.lastCreateSpec.Ports)
		}
	}
	if len(rt.lastCreateSpec.Ports) != 1 || rt.lastCreateSpec.Ports[0].HostIP != "127.0.0.1" {
		t.Errorf("Ports = %+v, want one ephemeral loopback binding", rt.lastCreateSpec.Ports)
	}
	if rt.createCalls != 1 {
		t.Errorf("settled passes created containers: createCalls = %d, want 1", rt.createCalls)
	}
}

// Direct exposure of the same port as a template's private publish must
// bind it once; the second binding made the start fail with address in use.
func TestController_Reconcile_DirectExposureOnPrivatePublishedPort_BindsOnce(t *testing.T) {
	rt := newFakeRuntime(25565)
	hp := 25565
	desired := &store.DesiredService{Name: "mc", Image: "img:v1", Port: 25565, HostPort: &hp, BindAddress: "public", PublishedPorts: []store.PublishedPort{
		{ContainerPort: 25565, HostPort: 25565, Protocol: store.PortProtocolTCP, Bind: "private"},
	}}
	c := New("mc", &fakeStore{svc: desired}, rt)

	for i := 0; i < 3; i++ {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
	}
	if n := len(rt.lastCreateSpec.Ports); n != 1 {
		t.Errorf("Ports = %+v, want exactly the exposure binding", rt.lastCreateSpec.Ports)
	}
	if rt.createCalls != 1 {
		t.Errorf("settled passes created containers: createCalls = %d, want 1", rt.createCalls)
	}
}

func TestController_Reconcile_ThroughputCapsReachContainerSpec(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "nginx:1", Port: 80,
		Resources: &store.ServiceResources{IOReadBps: 1 << 20, IOWriteBps: 2 << 20, NetMbit: 50},
	}
	c := New("web", &fakeStore{svc: desired}, rt)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	got := rt.lastCreateSpec.Resources
	if got == nil || got.IOReadBps != 1<<20 || got.IOWriteBps != 2<<20 || got.NetMbit != 50 {
		t.Errorf("created ContainerSpec.Resources = %+v, want io and net caps copied", got)
	}
}

func TestController_ResolveStorageEnv_RefusesNonS3BeforeReadingSecrets(t *testing.T) {
	for _, endpoint := range []string{
		store.AzureEndpointScheme + "https://acct.blob.core.windows.net", store.WebDAVEndpointScheme + "https://dav.example.com",
		store.SFTPEndpointScheme + "nas.example.com:22", store.ShareEndpointScheme + "s1", store.LocalEndpointScheme, store.AgentEndpointScheme + "n1",
	} {
		t.Run(endpoint, func(t *testing.T) {
			targets := &fakeStorageTargetStore{targets: map[string]store.BackupTarget{
				"bkt_1": {ID: "bkt_1", Provider: store.BackupProviderCustom, Endpoint: endpoint, Bucket: "data"},
			}}
			secrets := newFakeSecretResolver(map[string]string{
				"backup-target/bkt_1/access_key_id":     "acct",
				"backup-target/bkt_1/secret_access_key": "account-key",
			})
			c := New("web", &fakeStore{}, newFakeRuntime(0), WithStorageTargets(targets), WithSecretResolver(secrets))
			env, err := c.resolveStorageEnv(context.Background(), "bkt_1")
			if err == nil || env != nil {
				t.Fatalf("env has %d keys, err = %v, want a refusal", len(env), err)
			}
			if secrets.resolveCalls != 0 {
				t.Errorf("read %d secrets before refusing", secrets.resolveCalls)
			}
		})
	}
}
