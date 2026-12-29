package database

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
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
// pattern application.fakeStore and nginxdemo's tests already establish
// for internal/store.
type fakeStore struct {
	db  *store.DesiredDatabase
	err error
}

func (f *fakeStore) GetDesiredDatabase(_ context.Context, _ string) (*store.DesiredDatabase, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.db, nil
}

// fakeRuntime is a stateful fake, not just a call counter: it tracks an
// in-memory set of "containers" and "volumes" so multi-step scenarios
// (ensure volume, then create, then re-inspect) can be tested
// realistically, the same pattern application.fakeRuntime established.
type fakeRuntime struct {
	mu         sync.Mutex
	containers map[string]*docker.ContainerState
	volumes    map[string]bool
	nextID     int

	ensureVolumeErr    error
	createErr          error
	startErr           error
	stopErr            error
	removeErr          error
	updateResourcesErr error
	inspectErr         error

	createCalls          int
	ensureVolumeCalls    int
	updateResourcesCalls int
	stopCalls            int
	removeCalls          int
	// lastUpdateResourcesID/lastUpdateResources record the most recent
	// UpdateResources call's arguments, for tests asserting a
	// resource-only diff converges via a live update rather than a
	// recreate.
	lastUpdateResourcesID string
	lastUpdateResources   docker.Resources
	// lastCreateEnv records the Env of the most recent Create call, so a
	// test can assert exactly what a controller sent (e.g. which
	// MYSQL_*/POSTGRES_* keys), not just that Create was called.
	lastCreateEnv map[string]string
	// lastCreateSpec is the full spec passed to the most recent Create
	// call, for assertions (like the mesh DNS wiring tests) that need
	// more than just Env.
	lastCreateSpec docker.ContainerSpec

	// execWithInputCalls/lastExecCmd/lastExecInput record provisionCerts'
	// own calls (tls_mount.go): unlike Exec, which this package's
	// controller never calls, ExecWithInput is the real mechanism TLS
	// cert provisioning uses to write into a helper container's stdin, so
	// the fake actually drains and records it rather than just erroring.
	execWithInputCalls  int
	execWithInputErr    error
	lastExecContainerID string
	lastExecCmd         []string
	lastExecInput       []byte

	// execCalls/lastExecArgCmd/execErr back Exec itself: unused before
	// PITR (see ensureWALArchiveWritable, controller.go), which is the
	// first caller in this package that needs the plain no-stdin Exec
	// path, not just ExecWithInput above.
	execCalls      int
	lastExecArgCmd []string
	execArgCmds    [][]string
	execErr        error
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{
		containers: map[string]*docker.ContainerState{},
		volumes:    map[string]bool{},
	}
}

func (f *fakeRuntime) seed(name, image string, running bool) {
	f.seedWithPorts(name, image, running, nil)
}

// seedWithPorts is seed plus an observed Ports value, for tests that need
// a running container with specific published ports already in place
// (the public-access port-diff tests below), mirroring what a real
// InspectByName would report for an already-running container.
func (f *fakeRuntime) seedWithPorts(name, image string, running bool, ports []docker.PortBinding) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.containers[name] = &docker.ContainerState{ID: strconv.Itoa(f.nextID), Name: name, Image: image, Running: running, Ports: ports}
}

func (f *fakeRuntime) EnsureVolume(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureVolumeCalls++
	if f.ensureVolumeErr != nil {
		return f.ensureVolumeErr
	}
	f.volumes[name] = true
	return nil
}

// EnsureNetwork/RemoveNetwork/ListNetworksByPrefix are no-ops here: this
// controller never attaches a database container to a per-app network,
// only internal/reconcile/application's Controller does. Added purely
// to keep fakeRuntime satisfying docker.Runtime as that interface
// grows, the same pattern EnsureVolume above already follows.
func (f *fakeRuntime) EnsureNetwork(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (f *fakeRuntime) RemoveNetwork(_ context.Context, _ string) error {
	return nil
}

func (f *fakeRuntime) NetworkConnect(_ context.Context, _, _ string) error {
	return nil
}

func (f *fakeRuntime) NetworkDisconnect(_ context.Context, _, _ string, _ bool) error {
	return nil
}

func (f *fakeRuntime) ListNetworksByPrefix(_ context.Context, _ string) ([]docker.NetworkInfo, error) {
	return nil, nil
}

func (f *fakeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.inspectErr != nil {
		return nil, f.inspectErr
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
	if f.createErr != nil {
		return "", f.createErr
	}
	f.nextID++
	id := strconv.Itoa(f.nextID)
	f.containers[spec.Name] = &docker.ContainerState{ID: id, Name: spec.Name, Image: spec.Image, Labels: spec.Labels}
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
			// Certs and chown helpers share a prefix; a one-shot chown has already exited.
			cs.Running = !strings.HasPrefix(cs.Name, certsHelperPrefix)
		}
	}
	return nil
}

func (f *fakeRuntime) Stop(_ context.Context, id string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls++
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

func (f *fakeRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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

func (f *fakeRuntime) Events(_ context.Context) (<-chan docker.Event, <-chan error) {
	return nil, nil
}

// Exec is unused by this package's own tests: this controller reconciles
// container lifecycle, never runs a command inside one. internal/backup's
// Dumper is the real Exec caller, exercised by internal/backup's own
// tests instead. Stubbed here to satisfy docker.Runtime.
func (f *fakeRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execCalls++
	f.lastExecArgCmd = cmd
	f.execArgCmds = append(f.execArgCmds, cmd)
	if f.execErr != nil {
		return nil, f.execErr
	}
	return io.NopCloser(strings.NewReader("")), nil
}

// ExecWithInput backs provisionCerts' own use of it (tls_mount.go): it
// drains and records stdin (the tar archive) rather than erroring, so a
// TLS-enabled reconcile test can assert exactly what was written, the
// same real-mechanism testing this package already applies to Create/
// Start/Stop above.
func (f *fakeRuntime) ExecWithInput(_ context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execWithInputCalls++
	f.lastExecContainerID = containerID
	f.lastExecCmd = cmd
	if f.execWithInputErr != nil {
		return nil, f.execWithInputErr
	}
	input, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}
	f.lastExecInput = input
	return io.NopCloser(strings.NewReader("")), nil
}

func (f *fakeRuntime) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.containers)
}

func (f *fakeRuntime) hasVolume(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.volumes[name]
}

func conditionOf(t *testing.T, result reconcile.Result) reconcile.Condition {
	t.Helper()
	if len(result.Conditions) == 0 {
		t.Fatal("expected at least one condition, got none")
	}
	return result.Conditions[0]
}

func TestController_Reconcile_NoDesiredState(t *testing.T) {
	rt := newFakeRuntime()
	c := New("main", &fakeStore{err: store.ErrDatabaseNotFound}, rt)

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
	rt := newFakeRuntime()
	c := New("main", &fakeStore{err: errors.New("db unreachable")}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StoreError" {
		t.Errorf("condition = %+v, want Status=False Reason=StoreError", cond)
	}
}

func TestController_Reconcile_Suspended_RemovesRunningContainer(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7", Suspended: true}
	rt.seed(containerName("main"), "redis:7", true)
	if err := rt.EnsureVolume(context.Background(), dataVolumeName("main")); err != nil {
		t.Fatalf("EnsureVolume() error = %v", err)
	}

	c := New("main", &fakeStore{db: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "Suspended" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=Suspended", cond)
	}
	if n := rt.count(); n != 0 {
		t.Errorf("containers after suspend = %d, want 0", n)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (suspend must never create a container)", rt.createCalls)
	}
	if !rt.hasVolume(dataVolumeName("main")) {
		t.Error("data volume was removed by suspend, want it kept")
	}
}

func TestController_Reconcile_Suspended_RemoveFails_ReportsNotReady(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7", Suspended: true}
	rt.seed(containerName("main"), "redis:7", true)
	rt.removeErr = errors.New("permission denied")

	c := New("main", &fakeStore{db: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the removal failure to surface")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "SuspendFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=SuspendFailed", cond)
	}
}

func TestController_Reconcile_Suspended_NoContainer_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7", Suspended: true}

	c := New("main", &fakeStore{db: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionUnknown || cond.Reason != "Suspended" {
		t.Errorf("condition = %+v, want Status=Unknown Reason=Suspended", cond)
	}
	if n := rt.count(); n != 0 {
		t.Errorf("containers after suspend = %d, want 0", n)
	}
}

func TestController_Reconcile_Redis_FreshDeploy(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt)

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

	target := containerName("main")
	state, err := rt.InspectByName(context.Background(), target)
	if err != nil {
		t.Fatalf("InspectByName() error = %v", err)
	}
	if state == nil || state.Image != "redis:7" {
		t.Fatalf("state = %+v, want a container with image redis:7", state)
	}

	volName := dataVolumeName("main")
	if !rt.hasVolume(volName) {
		t.Errorf("expected volume %q to have been ensured", volName)
	}
}

func TestController_Reconcile_Redis_FreshDeploy_VersionDefaultsToLatest(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: ""}
	c := New("main", &fakeStore{db: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	state, err := rt.InspectByName(context.Background(), containerName("main"))
	if err != nil {
		t.Fatalf("InspectByName() error = %v", err)
	}
	if state == nil || state.Image != "redis:latest" {
		t.Fatalf("state = %+v, want image redis:latest when Version is empty", state)
	}
}

func TestController_Reconcile_Redis_AlreadyRunning_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	rt.seed(containerName("main"), "redis:7", true)

	c := New("main", &fakeStore{db: desired}, rt)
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

// TestController_Reconcile_Suspended_CredentialsNotRequired proves
// suspend short-circuits before the per-engine credentials check: a
// Postgres database with no credentials configured (a permanent,
// documented block on the normal path, see
// TestController_Reconcile_Postgres_AlwaysCredentialsBlocked) can still
// be suspended, since suspend only removes a container and never starts
// one.
func TestController_Reconcile_Suspended_CredentialsNotRequired(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16", Suspended: true}
	rt.seed(containerName("main"), "postgres:16", true)

	c := New("main", &fakeStore{db: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if conditionOf(t, result).Reason != "Suspended" {
		t.Errorf("condition = %+v, want Reason=Suspended", conditionOf(t, result))
	}
	if rt.count() != 0 {
		t.Errorf("count() = %d, want 0", rt.count())
	}
}

func TestController_Reconcile_Redis_RestartAfterCrash(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	rt.seed(containerName("main"), "redis:7", false) // exists, not running: crashed

	c := New("main", &fakeStore{db: desired}, rt)
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (a crashed container is restarted, not recreated)", rt.createCalls)
	}
}

func TestController_Reconcile_Redis_VersionBump_ReplacesInPlace(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), "redis:6", true)

	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}

	// Exactly one container for this database, never two: a version
	// bump must replace in place, not run old and new side by side.
	if got := rt.count(); got != 1 {
		t.Fatalf("container count after version bump = %d, want 1 (sequential replace, not blue-green)", got)
	}
	state, err := rt.InspectByName(context.Background(), containerName("main"))
	if err != nil {
		t.Fatalf("InspectByName() error = %v", err)
	}
	if state == nil || state.Image != "redis:7" {
		t.Fatalf("state = %+v, want the replaced container running redis:7", state)
	}
}

func TestController_Reconcile_Redis_VolumeFailure(t *testing.T) {
	rt := newFakeRuntime()
	rt.ensureVolumeErr = errors.New("disk full")
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the volume failure to surface")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "VolumeFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=VolumeFailed", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must not attempt to create a container without its volume", rt.createCalls)
	}
}

func TestController_Reconcile_Redis_CreateFails(t *testing.T) {
	rt := newFakeRuntime()
	rt.createErr = errors.New("no such image")
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the create failure to surface")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CreateFailed" {
		t.Errorf("condition = %+v, want Status=False Reason=CreateFailed", cond)
	}
}

// TestController_Reconcile_Redis_CreateSucceedsStartFails is the
// half-succeeded case the testing standard requires a test for: the
// container was created but never started. Reported under its own
// distinct reason so an operator can tell it apart from a clean create
// failure.
func TestController_Reconcile_Redis_CreateSucceedsStartFails(t *testing.T) {
	rt := newFakeRuntime()
	rt.startErr = errors.New("start failed")
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the start failure to surface")
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "StartFailedAfterCreate" {
		t.Errorf("condition = %+v, want Status=False Reason=StartFailedAfterCreate", cond)
	}
}

func TestController_Reconcile_Postgres_AlwaysCredentialsBlocked(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: credentials-blocked is a documented permanent state, not a transient failure", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
	if cond.Message == "" {
		t.Error("expected a non-empty Message explaining the block")
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must never start an unauthenticated postgres container", rt.createCalls)
	}
	if rt.ensureVolumeCalls != 0 {
		t.Errorf("ensureVolumeCalls = %d, want 0: must not touch Docker at all while blocked", rt.ensureVolumeCalls)
	}
}

func TestController_Reconcile_Postgres_CredentialsBlocked_EvenIfAlreadyRunning(t *testing.T) {
	// Even if something external created a postgres container out of
	// band, this controller's own Reconcile must never claim credit for
	// it or touch it: the credentials-blocked condition is unconditional
	// while postgresCreds is nil.
	rt := newFakeRuntime()
	rt.seed(containerName("main"), "postgres:16", true)
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
}

func TestController_Reconcile_Postgres_WithCredentials_Reconciles(t *testing.T) {
	// Proves the activation path: once credentials are supplied (as they
	// will be once envelope-encrypted secrets land), Postgres reconciles for real
	// through the same shared logic Redis uses, no rewrite needed.
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt, WithPostgresCredentials(&PostgresCredentials{
		Username: "levelrail",
		Password: "s3cret",
	}))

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

// tarFileNames decodes a tls_mount.go-produced tar archive and returns
// each entry's header, keyed by name, for a test to assert mode/owner/
// content against without hand-parsing the tar format itself.
func tarFileHeaders(t *testing.T, data []byte) map[string]*tar.Header {
	t.Helper()
	headers := map[string]*tar.Header{}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read tar entry: %v", err)
		}
		hdrCopy := *hdr
		headers[hdr.Name] = &hdrCopy
	}
	return headers
}

func TestController_Reconcile_Postgres_TLS_MountsCertsAndConfiguresSSL(t *testing.T) {
	rt := newFakeRuntime()
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-main")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	material := &TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt,
		WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}),
		WithTLS(material),
	)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}

	// Exactly one real database container survives: the certs helper
	// container is created, used, and removed within the same reconcile
	// pass (createCalls counts both; count() only counts what's still
	// there afterward).
	if rt.createCalls != 2 {
		t.Errorf("createCalls = %d, want 2 (certs helper + real database container)", rt.createCalls)
	}
	if got := rt.count(); got != 1 {
		t.Errorf("surviving container count = %d, want 1 (helper must be removed)", got)
	}

	wantCommand := postgresCommand(&TLSMaterial{}, defaultSlowQueryThresholdMs, false)
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}

	certsVol := certsVolumeName("main")
	foundMount := false
	for _, m := range rt.lastCreateSpec.Volumes {
		if m.Name == certsVol {
			foundMount = true
			if m.ContainerPath != certsMountPath {
				t.Errorf("certs mount path = %q, want %q", m.ContainerPath, certsMountPath)
			}
			if !m.ReadOnly {
				t.Error("certs volume must be mounted read-only")
			}
		}
	}
	if !foundMount {
		t.Errorf("database container Volumes = %+v, want a mount for %q", rt.lastCreateSpec.Volumes, certsVol)
	}
	if !rt.hasVolume(certsVol) {
		t.Errorf("expected certs volume %q to have been ensured", certsVol)
	}

	if rt.execWithInputCalls != 1 {
		t.Fatalf("execWithInputCalls = %d, want 1", rt.execWithInputCalls)
	}
	wantExecCmd := []string{"tar", "-xf", "-", "-C", certsHelperMountPath}
	if !reflect.DeepEqual(rt.lastExecCmd, wantExecCmd) {
		t.Errorf("exec command = %v, want %v", rt.lastExecCmd, wantExecCmd)
	}

	headers := tarFileHeaders(t, rt.lastExecInput)
	certHdr, ok := headers[tlsCertFile]
	if !ok {
		t.Fatalf("tar archive missing %q, got %+v", tlsCertFile, headers)
	}
	if certHdr.Mode != 0o644 || certHdr.Uid != dbTLSUID || certHdr.Gid != dbTLSGID {
		t.Errorf("%s header = mode %o uid %d gid %d, want mode 0644 uid/gid %d", tlsCertFile, certHdr.Mode, certHdr.Uid, certHdr.Gid, dbTLSUID)
	}
	keyHdr, ok := headers[tlsKeyFile]
	if !ok {
		t.Fatalf("tar archive missing %q, got %+v", tlsKeyFile, headers)
	}
	if keyHdr.Mode != 0o600 || keyHdr.Uid != dbTLSUID || keyHdr.Gid != dbTLSGID {
		t.Errorf("%s header = mode %o uid %d gid %d, want mode 0600 uid/gid %d", tlsKeyFile, keyHdr.Mode, keyHdr.Uid, keyHdr.Gid, dbTLSUID)
	}
}

// TestController_Reconcile_Postgres_TLS_NoCredentials_StillBlocked proves
// WithTLS alone doesn't bypass the credentials gate: Postgres still
// refuses to start unauthenticated even with a certificate configured,
// since TLS encrypts the connection but was never meant to be a
// substitute for authentication.
func TestController_Reconcile_Postgres_TLS_NoCredentials_StillBlocked(t *testing.T) {
	rt := newFakeRuntime()
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-main")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt, WithTLS(&TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

func TestController_Reconcile_Redis_TLS_DisablesPlaintextPort(t *testing.T) {
	rt := newFakeRuntime()
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-cache")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	material := &TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}
	desired := &store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}
	c := New("cache", &fakeStore{db: desired}, rt, WithTLS(material))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}

	wantCommand, wantPort := redisCommandAndPort(material, redisServerBin)
	if wantPort != redisTLSContainerPort {
		t.Fatalf("test setup: redisCommandAndPort port = %d, want %d", wantPort, redisTLSContainerPort)
	}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
	if rt.execWithInputCalls != 1 {
		t.Errorf("execWithInputCalls = %d, want 1", rt.execWithInputCalls)
	}
}

func TestController_Reconcile_Valkey_TLS_DisablesPlaintextPort(t *testing.T) {
	rt := newFakeRuntime()
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-kv")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	material := &TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}
	desired := &store.DesiredDatabase{Name: "kv", Engine: store.EngineValkey, Version: "8"}
	c := New("kv", &fakeStore{db: desired}, rt, WithTLS(material))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	wantCommand, _ := redisCommandAndPort(material, valkeyServerBin)
	if rt.lastCreateSpec.Command[0] != "valkey-server" {
		t.Errorf("TLS binary = %q, want valkey-server", rt.lastCreateSpec.Command[0])
	}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
	if rt.execWithInputCalls != 1 {
		t.Errorf("execWithInputCalls = %d, want 1", rt.execWithInputCalls)
	}

	plain := newFakeRuntime()
	if _, err := New("kv", &fakeStore{db: desired}, plain).Reconcile(context.Background()); err != nil {
		t.Fatalf("plain Reconcile() error = %v", err)
	}
	if len(plain.lastCreateSpec.Command) != 0 {
		t.Errorf("plain valkey Command = %v, want none", plain.lastCreateSpec.Command)
	}
}

// TestController_Reconcile_Postgres_PITR_MountsWALArchiveAndEnablesArchiving
// proves a brand-new PITR-enabled Postgres database gets the wal-archive
// volume mounted and the archive_mode/archive_command flags set, and
// that ensureWALArchiveWritable's chown runs against it.
func TestController_Reconcile_Postgres_PITR_MountsWALArchiveAndEnablesArchiving(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16", PITREnabled: true}
	c := New("main", &fakeStore{db: desired}, rt, WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}

	walVol := walArchiveVolumeName("main")
	if !rt.hasVolume(walVol) {
		t.Errorf("expected wal archive volume %q to have been ensured", walVol)
	}
	foundMount := false
	for _, m := range rt.lastCreateSpec.Volumes {
		if m.Name == walVol {
			foundMount = true
			if m.ContainerPath != postgresWALArchivePath {
				t.Errorf("wal archive mount path = %q, want %q", m.ContainerPath, postgresWALArchivePath)
			}
		}
	}
	if !foundMount {
		t.Errorf("database container Volumes = %+v, want a mount for %q", rt.lastCreateSpec.Volumes, walVol)
	}

	wantCommand := postgresCommand(nil, defaultSlowQueryThresholdMs, true)
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
	if rt.lastCreateSpec.Labels[pitrLabelKey] != "true" {
		t.Errorf("database container Labels[%q] = %q, want \"true\"", pitrLabelKey, rt.lastCreateSpec.Labels[pitrLabelKey])
	}

	if rt.execCalls != 1 {
		t.Fatalf("execCalls = %d, want 1 (the wal archive chown)", rt.execCalls)
	}
	wantChown := []string{"chown", "-R", "postgres:postgres", postgresWALArchivePath}
	if !reflect.DeepEqual(rt.lastExecArgCmd, wantChown) {
		t.Errorf("exec command = %v, want %v", rt.lastExecArgCmd, wantChown)
	}
}

// TestController_Reconcile_Postgres_PITR_AlreadyRunning_NoOp proves an
// already-converged PITR database (same label, same image, same ports)
// reconciles as a no-op, not a replace: pitrEnabledFromLabel's own doc
// comment explains why an observed label match, not merely "PITR is
// active," is what this depends on.
func TestController_Reconcile_Postgres_PITR_AlreadyRunning_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	target := containerName("main")
	rt.seed(target, "postgres:16", true)
	rt.containers[target].Labels = map[string]string{pitrLabelKey: "true"}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16", PITREnabled: true}
	c := New("main", &fakeStore{db: desired}, rt, WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (already converged, must be a no-op)", rt.createCalls)
	}
	// Still chowned: ensureWALArchiveWritable's own doc comment explains
	// why this runs every pass, not only right after a fresh create.
	if rt.execCalls != 1 {
		t.Errorf("execCalls = %d, want 1", rt.execCalls)
	}
}

// TestController_Reconcile_Postgres_PITR_EnableTriggersReplace proves
// toggling PITREnabled on an already-running, pre-existing (no label at
// all, the same shape every database container created before this
// feature existed has) container replaces it, picking up the wal-archive
// volume and archive command it never had.
func TestController_Reconcile_Postgres_PITR_EnableTriggersReplace(t *testing.T) {
	rt := newFakeRuntime()
	target := containerName("main")
	rt.seed(target, "postgres:16", true) // no labels at all, pre-PITR shape
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16", PITREnabled: true}
	c := New("main", &fakeStore{db: desired}, rt, WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Fatalf("condition = %+v, want Status=True Reason=Deployed", cond)
	}
	if rt.stopCalls != 1 || rt.createCalls != 1 {
		t.Errorf("stopCalls = %d, createCalls = %d, want 1, 1 (a sequential replace)", rt.stopCalls, rt.createCalls)
	}
	if rt.lastCreateSpec.Labels[pitrLabelKey] != "true" {
		t.Errorf("database container Labels[%q] = %q, want \"true\"", pitrLabelKey, rt.lastCreateSpec.Labels[pitrLabelKey])
	}
}

// TestController_Reconcile_Postgres_NoPITR_PreExisting_NoOp is the
// regression this package's diff logic must never reintroduce: a
// pre-existing, PITR-never-enabled database container (no pitrLabelKey
// label at all, since it predates this feature) must reconcile as a
// no-op, not get replaced merely because it lacks a label PITREnabled:
// false was never going to set anyway. Caught for real while building
// this feature: an earlier version of the label diff compared the
// observed label's raw string directly against spec.Labels' always-
// present "false" value, which would have restarted every existing
// database container on the first reconcile pass after this feature
// shipped.
func TestController_Reconcile_Postgres_NoPITR_PreExisting_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	target := containerName("main")
	rt.seed(target, "postgres:16", true) // no labels at all
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt, WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}))

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0 (must not replace a pre-existing container just because it predates the PITR label)", rt.createCalls)
	}
}

// TestController_Reconcile_TLS_AlreadyRunning_NeverReprovisions proves
// the "generate/write at creation time, not every reconcile pass"
// invariant WithTLS's own doc comment establishes: reconciling an
// already-running TLS database a second time must not call
// ExecWithInput again, since the certs volume already holds the same
// stable material from the first create.
func TestController_Reconcile_TLS_AlreadyRunning_NeverReprovisions(t *testing.T) {
	rt := newFakeRuntime()
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-cache")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	material := &TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}
	desired := &store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}
	c := New("cache", &fakeStore{db: desired}, rt, WithTLS(material))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("first Reconcile() error = %v", err)
	}
	if rt.execWithInputCalls != 1 {
		t.Fatalf("execWithInputCalls after first reconcile = %d, want 1", rt.execWithInputCalls)
	}

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("second Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("second condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.execWithInputCalls != 1 {
		t.Errorf("execWithInputCalls after second reconcile = %d, want still 1 (no reprovisioning)", rt.execWithInputCalls)
	}
}

func TestController_Reconcile_MySQL_AlwaysCredentialsBlocked(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMySQL, Version: "8"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: credentials-blocked is a documented permanent state, not a transient failure", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
	if cond.Message == "" {
		t.Error("expected a non-empty Message explaining the block")
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must never start an unauthenticated mysql container", rt.createCalls)
	}
	if rt.ensureVolumeCalls != 0 {
		t.Errorf("ensureVolumeCalls = %d, want 0: must not touch Docker at all while blocked", rt.ensureVolumeCalls)
	}
}

func TestController_Reconcile_MySQL_CredentialsBlocked_EvenIfAlreadyRunning(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), "mysql:8", true)
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMySQL, Version: "8"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
}

func TestController_Reconcile_MySQL_WithCredentials_Reconciles(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMySQL, Version: "8"}
	c := New("main", &fakeStore{db: desired}, rt, WithMySQLCredentials(&MySQLCredentials{
		Username: "levelrail",
		Password: "s3cret",
	}))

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

func TestController_Reconcile_MySQL_WithCredentials_SetsRootAndUserEnv(t *testing.T) {
	// MySQL's own image requires MYSQL_ROOT_PASSWORD (or an explicit
	// opt-out) to start at all, unlike Postgres where POSTGRES_PASSWORD
	// alone is enough: this asserts the container spec actually carries
	// both the root password and the dbName-scoped user/database, not
	// just the user side Postgres' own shape would suggest by analogy.
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMySQL, Version: "8"}
	c := New("main", &fakeStore{db: desired}, rt, WithMySQLCredentials(&MySQLCredentials{
		Username: "main",
		Password: "s3cret",
	}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	env := rt.lastCreateEnv
	if env["MYSQL_ROOT_PASSWORD"] != "s3cret" {
		t.Errorf("MYSQL_ROOT_PASSWORD = %q, want %q", env["MYSQL_ROOT_PASSWORD"], "s3cret")
	}
	if env["MYSQL_DATABASE"] != "main" {
		t.Errorf("MYSQL_DATABASE = %q, want %q", env["MYSQL_DATABASE"], "main")
	}
	if env["MYSQL_USER"] != "main" {
		t.Errorf("MYSQL_USER = %q, want %q", env["MYSQL_USER"], "main")
	}
	if env["MYSQL_PASSWORD"] != "s3cret" {
		t.Errorf("MYSQL_PASSWORD = %q, want %q", env["MYSQL_PASSWORD"], "s3cret")
	}
}

func TestController_Reconcile_MongoDB_AlwaysCredentialsBlocked(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMongoDB, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: credentials-blocked is a documented permanent state, not a transient failure", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must never start an unauthenticated mongodb container", rt.createCalls)
	}
	if rt.ensureVolumeCalls != 0 {
		t.Errorf("ensureVolumeCalls = %d, want 0: must not touch Docker at all while blocked", rt.ensureVolumeCalls)
	}
}

func TestController_Reconcile_MongoDB_WithCredentials_Reconciles(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMongoDB, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithMongoDBCredentials(&MongoDBCredentials{
		Username: "levelrail",
		Password: "s3cret",
	}))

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

func TestController_Reconcile_MongoDB_WithCredentials_SetsRootEnv(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMongoDB, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithMongoDBCredentials(&MongoDBCredentials{
		Username: "levelrail",
		Password: "s3cret",
	}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	env := rt.lastCreateEnv
	if env["MONGO_INITDB_ROOT_USERNAME"] != "levelrail" {
		t.Errorf("MONGO_INITDB_ROOT_USERNAME = %q, want %q", env["MONGO_INITDB_ROOT_USERNAME"], "levelrail")
	}
	if env["MONGO_INITDB_ROOT_PASSWORD"] != "s3cret" {
		t.Errorf("MONGO_INITDB_ROOT_PASSWORD = %q, want %q", env["MONGO_INITDB_ROOT_PASSWORD"], "s3cret")
	}
}

// TestController_Reconcile_MongoDB_UsesOfficialMongoImage guards
// dockerImageFor's one real mapping: the registry id is "mongodb" (see
// database_engines.yaml), but Docker Hub's official image is "mongo",
// not "mongodb". Getting this wrong means every MongoDB database fails
// to start with an image-not-found error, not a credentials block, so
// this is worth its own explicit test rather than trusting the env-var
// assertions above to have caught it (they don't inspect the image name
// at all).
func TestController_Reconcile_MongoDB_UsesOfficialMongoImage(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMongoDB, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithMongoDBCredentials(&MongoDBCredentials{
		Username: "levelrail",
		Password: "s3cret",
	}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.lastCreateSpec.Image != "mongo:7" {
		t.Errorf("created image = %q, want %q", rt.lastCreateSpec.Image, "mongo:7")
	}
}

func TestController_Reconcile_MariaDB_AlwaysCredentialsBlocked(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMariaDB, Version: "11"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: credentials-blocked is a documented permanent state, not a transient failure", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must never start an unauthenticated mariadb container", rt.createCalls)
	}
	if rt.ensureVolumeCalls != 0 {
		t.Errorf("ensureVolumeCalls = %d, want 0: must not touch Docker at all while blocked", rt.ensureVolumeCalls)
	}
}

func TestController_Reconcile_MariaDB_CredentialsBlocked_EvenIfAlreadyRunning(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), "mariadb:11", true)
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMariaDB, Version: "11"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
}

func TestController_Reconcile_MariaDB_WithCredentials_Reconciles(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMariaDB, Version: "11"}
	c := New("main", &fakeStore{db: desired}, rt, WithMariaDBCredentials(&MariaDBCredentials{
		Username: "main",
		Password: "s3cret",
	}))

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
	if rt.lastCreateSpec.Image != "mariadb:11" {
		t.Errorf("created image = %q, want %q", rt.lastCreateSpec.Image, "mariadb:11")
	}
}

// TestController_Reconcile_MariaDB_WithCredentials_SetsMariaDBEnv guards
// this controller's own real deviation from copy-pasting MySQL's shape
// unchanged: the mariadb image prefers MARIADB_* env vars over MYSQL_*
// (see MariaDBCredentials' own doc comment), so this asserts the
// container spec actually carries the MariaDB-native names, not the
// MySQL ones.
func TestController_Reconcile_MariaDB_WithCredentials_SetsMariaDBEnv(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMariaDB, Version: "11"}
	c := New("main", &fakeStore{db: desired}, rt, WithMariaDBCredentials(&MariaDBCredentials{
		Username: "main",
		Password: "s3cret",
	}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	env := rt.lastCreateEnv
	if env["MARIADB_ROOT_PASSWORD"] != "s3cret" {
		t.Errorf("MARIADB_ROOT_PASSWORD = %q, want %q", env["MARIADB_ROOT_PASSWORD"], "s3cret")
	}
	if env["MARIADB_DATABASE"] != "main" {
		t.Errorf("MARIADB_DATABASE = %q, want %q", env["MARIADB_DATABASE"], "main")
	}
	if env["MARIADB_USER"] != "main" {
		t.Errorf("MARIADB_USER = %q, want %q", env["MARIADB_USER"], "main")
	}
	if env["MARIADB_PASSWORD"] != "s3cret" {
		t.Errorf("MARIADB_PASSWORD = %q, want %q", env["MARIADB_PASSWORD"], "s3cret")
	}
	if _, ok := env["MYSQL_ROOT_PASSWORD"]; ok {
		t.Error("MYSQL_ROOT_PASSWORD set on a mariadb container, want only MARIADB_* names")
	}
}

func TestController_Reconcile_KeyDB_FreshDeploy(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineKeyDB, Version: "latest"}
	c := New("main", &fakeStore{db: desired}, rt)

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

	volName := dataVolumeName("main")
	if !rt.hasVolume(volName) {
		t.Errorf("expected volume %q to have been ensured", volName)
	}
}

func TestController_Reconcile_KeyDB_AlreadyRunning_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineKeyDB, Version: "latest"}
	rt.seed(containerName("main"), "eqalpha/keydb:latest", true)

	c := New("main", &fakeStore{db: desired}, rt)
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

// TestController_Reconcile_KeyDB_UsesEqalphaImage guards
// dockerImageFor's second real mapping: the registry id is "keydb", but
// there is no official Docker-Hub-library "keydb" image, only the
// maintained "eqalpha/keydb" one. Getting this wrong means every KeyDB
// database fails to start with an image-not-found error, not a
// credentials block (KeyDB needs none), so this is worth its own
// explicit test, the same reasoning
// TestController_Reconcile_MongoDB_UsesOfficialMongoImage already
// establishes for MongoDB's own image-name mapping.
func TestController_Reconcile_KeyDB_UsesEqalphaImage(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineKeyDB, Version: "latest"}
	c := New("main", &fakeStore{db: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.lastCreateSpec.Image != "eqalpha/keydb:latest" {
		t.Errorf("created image = %q, want %q", rt.lastCreateSpec.Image, "eqalpha/keydb:latest")
	}
}

func TestController_Reconcile_Dragonfly_FreshDeploy(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineDragonfly, Version: "v1.27.1"}
	c := New("main", &fakeStore{db: desired}, rt)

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

	volName := dataVolumeName("main")
	if !rt.hasVolume(volName) {
		t.Errorf("expected volume %q to have been ensured", volName)
	}
}

func TestController_Reconcile_Dragonfly_AlreadyRunning_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineDragonfly, Version: "v1.27.1"}
	rt.seed(containerName("main"), "docker.dragonflydb.io/dragonflydb/dragonfly:v1.27.1", true)

	c := New("main", &fakeStore{db: desired}, rt)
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

// TestController_Reconcile_Dragonfly_UsesDragonflyDBImage guards
// dockerImageMapping's Dragonfly entry: the registry id is "dragonfly",
// but the maintained image lives under docker.dragonflydb.io, not Docker
// Hub, the same "worth its own explicit test" reasoning
// TestController_Reconcile_KeyDB_UsesEqalphaImage already establishes.
func TestController_Reconcile_Dragonfly_UsesDragonflyDBImage(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineDragonfly, Version: "v1.27.1"}
	c := New("main", &fakeStore{db: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	wantImage := "docker.dragonflydb.io/dragonflydb/dragonfly:v1.27.1"
	if rt.lastCreateSpec.Image != wantImage {
		t.Errorf("created image = %q, want %q", rt.lastCreateSpec.Image, wantImage)
	}
}

// TestController_Reconcile_Dragonfly_SetsDbfilenameCommand guards the
// restore data-loss fix: Dragonfly defaults to dbfilename
// "dump-{timestamp}", not "dump.rdb", so without this override
// restoreRedisLike's /data/dump.rdb write is never loaded back on
// restart and Restore silently no-ops.
func TestController_Reconcile_Dragonfly_SetsDbfilenameCommand(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineDragonfly, Version: "v1.27.1"}
	c := New("main", &fakeStore{db: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	wantCommand := []string{"--dbfilename", "dump"}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("created command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
}

func TestController_Reconcile_ClickHouse_AlwaysCredentialsBlocked(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineClickHouse, Version: "24.8"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil: credentials-blocked is a documented permanent state, not a transient failure", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: must never start an unauthenticated clickhouse container", rt.createCalls)
	}
	if rt.ensureVolumeCalls != 0 {
		t.Errorf("ensureVolumeCalls = %d, want 0: must not touch Docker at all while blocked", rt.ensureVolumeCalls)
	}
}

func TestController_Reconcile_ClickHouse_CredentialsBlocked_EvenIfAlreadyRunning(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), "clickhouse/clickhouse-server:24.8", true)
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineClickHouse, Version: "24.8"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CredentialsNotConfigured" {
		t.Errorf("condition = %+v, want Status=False Reason=CredentialsNotConfigured", cond)
	}
}

func TestController_Reconcile_ClickHouse_WithCredentials_Reconciles(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineClickHouse, Version: "24.8"}
	c := New("main", &fakeStore{db: desired}, rt, WithClickHouseCredentials(&ClickHouseCredentials{
		Username: "main",
		Password: "s3cret",
	}))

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
	if rt.lastCreateSpec.Image != "clickhouse/clickhouse-server:24.8" {
		t.Errorf("created image = %q, want %q", rt.lastCreateSpec.Image, "clickhouse/clickhouse-server:24.8")
	}
}

func TestController_Reconcile_ClickHouse_WithCredentials_SetsEnv(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineClickHouse, Version: "24.8"}
	c := New("main", &fakeStore{db: desired}, rt, WithClickHouseCredentials(&ClickHouseCredentials{
		Username: "main",
		Password: "s3cret",
	}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	env := rt.lastCreateEnv
	if env["CLICKHOUSE_DB"] != "main" {
		t.Errorf("CLICKHOUSE_DB = %q, want %q", env["CLICKHOUSE_DB"], "main")
	}
	if env["CLICKHOUSE_USER"] != "main" {
		t.Errorf("CLICKHOUSE_USER = %q, want %q", env["CLICKHOUSE_USER"], "main")
	}
	if env["CLICKHOUSE_PASSWORD"] != "s3cret" {
		t.Errorf("CLICKHOUSE_PASSWORD = %q, want %q", env["CLICKHOUSE_PASSWORD"], "s3cret")
	}
	if env["CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT"] != "1" {
		t.Errorf("CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT = %q, want %q", env["CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT"], "1")
	}
}

func TestController_Reconcile_UnknownEngine(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: "cassandra", Version: "5"}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error for an unrecognized engine")
	}
	cond := conditionOf(t, result)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "UnknownEngine" {
		t.Errorf("condition = %+v, want Status=False Reason=UnknownEngine", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0", rt.createCalls)
	}
}

func TestController_Name(t *testing.T) {
	c := New("main", &fakeStore{}, newFakeRuntime())
	if got, want := c.Name(), "database/main"; got != want {
		t.Errorf("Name() = %q, want %q", got, want)
	}
}

func TestContainerName_DeterministicPerDatabase_NotPerVersion(t *testing.T) {
	a := containerName("main")
	b := containerName("main")
	other := containerName("cache")

	if a != b {
		t.Errorf("containerName is not deterministic: %q != %q for the same input", a, b)
	}
	if a == other {
		t.Errorf("containerName collided for different databases: %q", a)
	}
	if !strings.HasPrefix(a, "db-") {
		t.Errorf("containerName(%q) = %q, want it prefixed with db-", "main", a)
	}
}

func TestDataVolumeName_StableAndDistinctFromContainerName(t *testing.T) {
	vol := dataVolumeName("main")
	cname := containerName("main")
	if vol == cname {
		t.Errorf("dataVolumeName and containerName collided: %q", vol)
	}
	if !strings.HasPrefix(vol, "db-main") {
		t.Errorf("dataVolumeName(%q) = %q, want it prefixed with db-main", "main", vol)
	}
}

func TestVersionOrDefault(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty defaults to latest", in: "", want: "latest"},
		{name: "explicit version passed through", in: "16", want: "16"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionOrDefault(tt.in); got != tt.want {
				t.Errorf("versionOrDefault(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestWithMeshDNSAddr_SetsContainerSpecDNS(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithMeshDNSAddr("172.17.0.1"))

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

func TestWithMeshDNSFunc_WinsOverStaticAddr(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithMeshDNSAddr("172.17.0.1"),
		WithMeshDNSFunc(func() []string { return []string{"172.18.0.1", "10.0.0.2"} }))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if want := []string{"172.18.0.1", "10.0.0.2"}; !reflect.DeepEqual(rt.lastCreateSpec.DNS, want) {
		t.Errorf("DNS = %+v, want %+v", rt.lastCreateSpec.DNS, want)
	}
}

// TestWithMeshDNSAddr_NotConfigured_LeavesDNSNil is the regression-safety
// half of the mesh DNS test: without WithMeshDNSAddr (the default, and
// every database before this option existed), Create must never see a
// non-nil DNS field. This is the test that would actually fail if the
// wiring accidentally set DNS unconditionally instead of gating on
// meshDNSAddr being configured.
func TestWithMeshDNSAddr_NotConfigured_LeavesDNSNil(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt) // no WithMeshDNSAddr

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateSpec.DNS; got != nil {
		t.Errorf("created ContainerSpec.DNS = %+v, want nil", got)
	}
}

// TestController_Reconcile_PublicAccess_FreshDeploy_SetsPortBinding is
// the fake-runtime proof that PubliclyAccessible/PublicPort
// (migrations/0026_database_public_access.sql) actually reaches the
// created ContainerSpec: engine's own container port bound to the host
// port SetDatabasePublicAccess assigned. The live-Docker counterpart
// (controller_live_test.go) proves the same thing against a real daemon.
func TestController_Reconcile_PublicAccess_FreshDeploy_SetsPortBinding(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16379,
	}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed", cond)
	}

	want := []docker.PortBinding{{ContainerPort: redisContainerPort, HostPort: 16379, HostIP: "127.0.0.1"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_PublicAccess_BindAddress_PublicIsExplicitOptIn
// is the database counterpart to the application controller's own
// identically-named test: an explicit "public" PublicBindAddress
// resolves to 0.0.0.0, and empty (the state every publicly accessible
// database had before this field existed) resolves to loopback-only via
// TestController_Reconcile_PublicAccess_FreshDeploy_SetsPortBinding's own
// assertion above, not Docker's own 0.0.0.0 default.
func TestController_Reconcile_PublicAccess_BindAddress_PublicIsExplicitOptIn(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16379, PublicBindAddress: "public",
	}
	c := New("main", &fakeStore{db: desired}, rt, WithRedisCredentials(&RedisCredentials{Password: "pw"}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	want := []docker.PortBinding{{ContainerPort: redisContainerPort, HostPort: 16379, HostIP: "0.0.0.0"}}
	if got := rt.lastCreateSpec.Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("created ContainerSpec.Ports = %+v, want %+v", got, want)
	}
}

// TestController_Reconcile_PublicAccess_BindAddress_InvalidFailsReconcile
// proves a malformed PublicBindAddress (stored state corrupted some
// other way than through SetDatabasePublicAccess, which validates and
// resolves it before it ever reaches here) fails the reconcile with a
// NotReady condition rather than silently falling back to any
// particular interface.
func TestController_Reconcile_PublicAccess_BindAddress_InvalidFailsReconcile(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16379, PublicBindAddress: "not-a-value",
	}
	c := New("main", &fakeStore{db: desired}, rt, WithRedisCredentials(&RedisCredentials{Password: "pw"}))

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want an error for an invalid public bind address")
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionFalse || cond.Reason != "BindAddressInvalid" {
		t.Errorf("condition = %+v, want Status=False Reason=BindAddressInvalid", cond)
	}
}

// TestController_Reconcile_PublicAccess_NotConfigured_LeavesPortsNil is
// the regression-safety half, the same shape
// TestWithMeshDNSAddr_NotConfigured_LeavesDNSNil already establishes for
// mesh DNS: every database before PubliclyAccessible existed, and every
// database that never enables it, must produce a byte-identical
// ContainerSpec.Ports (nil) to before this field existed.
func TestController_Reconcile_PublicAccess_NotConfigured_LeavesPortsNil(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateSpec.Ports; got != nil {
		t.Errorf("created ContainerSpec.Ports = %+v, want nil", got)
	}
}

// TestController_Reconcile_PublicAccess_ChangedWhileRunning_ReplacesInPlace
// proves the fix reconcileEngine's own switch needed: a database already
// running with the old port configuration (here, none at all) must be
// replaced, not silently left alone, when desired state now wants a
// different one. Before this case existed, only an image change ever
// triggered a replace, so a public-access toggle on an already-running
// database would have been permanently ignored.
func TestController_Reconcile_PublicAccess_ChangedWhileRunning_ReplacesInPlace(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), "redis:7", true) // running, no published ports yet

	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16379,
	}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed (a port change must be applied, not ignored)", cond)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1: a port-only change must still go through replaceContainer", rt.createCalls)
	}
	if got := rt.count(); got != 1 {
		t.Errorf("container count = %d, want 1: replace, not blue-green", got)
	}
}

// TestController_Reconcile_PublicAccess_AlreadyMatching_NoOp is the
// no-op counterpart: a running container whose observed ports already
// equal desired must not be replaced on every reconcile pass, the same
// level-triggered-but-idempotent requirement
// TestController_Reconcile_Redis_AlreadyRunning_NoOp already establishes
// for the plain no-public-access case.
func TestController_Reconcile_PublicAccess_AlreadyMatching_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	rt.seedWithPorts(containerName("main"), "redis:7", true, []docker.PortBinding{
		{ContainerPort: redisContainerPort, HostPort: 16379, HostIP: "127.0.0.1", Protocol: "tcp"},
	})

	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16379,
	}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "AlreadyRunning" {
		t.Errorf("condition = %+v, want Status=True Reason=AlreadyRunning", cond)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: matching ports must be a no-op", rt.createCalls)
	}
}

// TestController_Reconcile_PublicAccess_BindAddressDrift_ReplacesInPlace
// proves the flip side of the no-op test above: a running container
// whose observed bind IP no longer matches desired (an operator changed
// PublicBindAddress, or an already-running database is converging onto
// its post-migration explicit bind for the first time) must be
// replaced, the same drift portsMatch's own doc comment describes.
func TestController_Reconcile_PublicAccess_BindAddressDrift_ReplacesInPlace(t *testing.T) {
	rt := newFakeRuntime()
	rt.seedWithPorts(containerName("main"), "redis:7", true, []docker.PortBinding{
		{ContainerPort: redisContainerPort, HostPort: 16379, HostIP: "0.0.0.0", Protocol: "tcp"},
	})

	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16379, PublicBindAddress: "private",
	}
	c := New("main", &fakeStore{db: desired}, rt)

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want Status=True Reason=Deployed (a bind-address change must be applied, not ignored)", cond)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1: a bind-address-only change must still go through replaceContainer", rt.createCalls)
	}
}

func TestPortsMatch(t *testing.T) {
	tests := []struct {
		name              string
		observed, desired []docker.PortBinding
		want              bool
	}{
		{name: "both nil", observed: nil, desired: nil, want: true},
		{
			name:     "identical binding",
			observed: []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, Protocol: "tcp"}},
			desired:  []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379}},
			want:     true, // empty Protocol normalizes to "tcp"
		},
		{
			name:     "different host port",
			observed: []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, Protocol: "tcp"}},
			desired:  []docker.PortBinding{{ContainerPort: 6379, HostPort: 16380}},
			want:     false,
		},
		{
			name:     "observed has a binding, desired has none",
			observed: []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, Protocol: "tcp"}},
			desired:  nil,
			want:     false,
		},
		{
			name:     "identical binding including bind IP",
			observed: []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, HostIP: "127.0.0.1", Protocol: "tcp"}},
			desired:  []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, HostIP: "127.0.0.1"}},
			want:     true,
		},
		{
			name:     "different bind IP",
			observed: []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, HostIP: "0.0.0.0", Protocol: "tcp"}},
			desired:  []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, HostIP: "127.0.0.1"}},
			want:     false,
		},
		{
			name: "legacy implicit dual-stack bind never matches the new explicit single-address one",
			observed: []docker.PortBinding{
				{ContainerPort: 6379, HostPort: 16379, HostIP: "0.0.0.0", Protocol: "tcp"},
				{ContainerPort: 6379, HostPort: 16379, HostIP: "::", Protocol: "tcp"},
			},
			desired: []docker.PortBinding{{ContainerPort: 6379, HostPort: 16379, HostIP: "0.0.0.0"}},
			want:    false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := portsMatch(tt.observed, tt.desired); got != tt.want {
				t.Errorf("portsMatch(%+v, %+v) = %v, want %v", tt.observed, tt.desired, got, tt.want)
			}
		})
	}
}

// TestController_Reconcile_Resources_ReachesContainerSpec confirms
// desired.Resources converts into ContainerSpec.Resources exactly like
// application.toContainerSpec's own conversion, the same
// MemoryBytes/NanoCPUs field-for-field mapping.
func TestController_Reconcile_Resources_ReachesContainerSpec(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{
		Name:    "main",
		Engine:  store.EngineRedis,
		Version: "7",
		Resources: &store.ServiceResources{
			MemoryBytes:     512 * 1024 * 1024,
			NanoCPUs:        500_000_000,
			SwapMemoryBytes: 1024 * 1024 * 1024,
			CPUSetCPUs:      "0-1",
		},
	}
	c := New("main", &fakeStore{db: desired}, rt)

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

// TestController_Reconcile_Resources_NilLeavesContainerSpecResourcesNil is
// the regression-safety half: every database saved before this field
// existed has a nil Resources, and this must keep producing a nil
// ContainerSpec.Resources, i.e. an unbounded container, identical to
// today's behavior.
func TestController_Reconcile_Resources_NilLeavesContainerSpecResourcesNil(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"} // Resources unset
	c := New("main", &fakeStore{db: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	if got := rt.lastCreateSpec.Resources; got != nil {
		t.Errorf("created ContainerSpec.Resources = %+v, want nil", got)
	}
}

// TestController_Teardown_RemovesRunningContainer covers the create
// case an ephemeral preview database's teardown depends on: a running
// container gets stopped and removed in one call.
func TestController_Teardown_RemovesRunningContainer(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("previewdb"), "postgres:16", true)

	c := New("previewdb", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}
	if got := rt.count(); got != 0 {
		t.Errorf("containers after teardown = %d, want 0", got)
	}
}

// TestController_Teardown_StoppedContainer_RemovesWithoutStopping covers
// a database container that crashed or was already stopped: Teardown
// must still remove it, without calling Stop on an already-stopped
// container.
func TestController_Teardown_StoppedContainer_RemovesWithoutStopping(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("previewdb"), "postgres:16", false)

	c := New("previewdb", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}
	if got := rt.count(); got != 0 {
		t.Errorf("containers after teardown = %d, want 0", got)
	}
}

// TestController_Teardown_NoContainer_NoOp covers a preview whose
// ephemeral database was tracked but never actually reconciled into a
// running container (e.g. torn down before its first reconcile pass):
// not an error, the same "not found is a valid observed state"
// tolerance InspectByName's own doc comment establishes.
func TestController_Teardown_NoContainer_NoOp(t *testing.T) {
	rt := newFakeRuntime()
	c := New("previewdb", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}
}

// TestController_Teardown_HalfSucceeded_RemoveFailsThenRetrySucceeds is
// the half-succeeded case this codebase's own testing standard requires
// for every reconciler (CLAUDE.md section 7): a crash or a transient
// Docker error between Stop and Remove must leave the container in a
// state a second Teardown call can still finish cleanly, not stuck or
// double-stopped.
func TestController_Teardown_HalfSucceeded_RemoveFailsThenRetrySucceeds(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("previewdb"), "postgres:16", true)
	rt.removeErr = errors.New("engine temporarily unavailable")

	c := New("previewdb", &fakeStore{}, rt)
	if err := c.Teardown(context.Background()); err == nil {
		t.Fatal("Teardown() error = nil, want the remove failure to surface")
	}
	if got := rt.count(); got != 1 {
		t.Fatalf("containers after failed teardown = %d, want 1 (still present for retry)", got)
	}
	state, err := rt.InspectByName(context.Background(), containerName("previewdb"))
	if err != nil {
		t.Fatalf("InspectByName() error = %v", err)
	}
	if state == nil || state.Running {
		t.Fatalf("state after failed teardown = %+v, want a stopped container left for retry", state)
	}

	rt.removeErr = nil
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatalf("retried Teardown() error = %v", err)
	}
	if got := rt.count(); got != 0 {
		t.Errorf("containers after retried teardown = %d, want 0", got)
	}
}

// TestController_Teardown covers Teardown's own branches: no container to
// clean up, a running container (stop then remove), a stopped container
// (remove only), and each of Docker's own calls failing along the way.
// Callers (handleSetAppNode/handleSetDatabaseNode's teardown dispatch)
// treat a moved-off-this-node or deleted database exactly this way: best-
// effort cleanup, never re-reconciled here again once desired state has
// moved on.
func TestController_Teardown(t *testing.T) {
	tests := []struct {
		name           string
		seedRunning    *bool // nil: no container seeded
		inspectErr     error
		stopErr        error
		removeErr      error
		wantErr        bool
		wantStopCalls  int
		wantRemoveCall int
	}{
		{
			name:        "no container: no-op",
			seedRunning: nil,
		},
		{
			name:           "running container: stops then removes",
			seedRunning:    boolPtr(true),
			wantStopCalls:  1,
			wantRemoveCall: 1,
		},
		{
			name:           "stopped container: removes only",
			seedRunning:    boolPtr(false),
			wantStopCalls:  0,
			wantRemoveCall: 1,
		},
		{
			name:       "inspect fails: propagates error, no stop/remove attempted",
			inspectErr: errors.New("inspect failed"),
			wantErr:    true,
		},
		{
			name:          "stop fails: propagates error, remove never attempted",
			seedRunning:   boolPtr(true),
			stopErr:       errors.New("stop failed"),
			wantErr:       true,
			wantStopCalls: 1,
		},
		{
			name:           "remove fails: propagates error",
			seedRunning:    boolPtr(true),
			removeErr:      errors.New("remove failed"),
			wantErr:        true,
			wantStopCalls:  1,
			wantRemoveCall: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := newFakeRuntime()
			rt.inspectErr = tt.inspectErr
			rt.stopErr = tt.stopErr
			rt.removeErr = tt.removeErr
			if tt.seedRunning != nil {
				rt.seed(containerName("main"), "redis:7", *tt.seedRunning)
			}
			c := New("main", &fakeStore{}, rt)

			err := c.Teardown(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("Teardown() error = %v, wantErr %v", err, tt.wantErr)
			}
			if rt.stopCalls != tt.wantStopCalls {
				t.Errorf("stopCalls = %d, want %d", rt.stopCalls, tt.wantStopCalls)
			}
			if rt.removeCalls != tt.wantRemoveCall {
				t.Errorf("removeCalls = %d, want %d", rt.removeCalls, tt.wantRemoveCall)
			}
		})
	}
}

func TestController_Reconcile_Postgres_NoTLS_SetsSlowQueryLogFlagByDefault(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt,
		WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}),
	)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	wantCommand := []string{"postgres", "-c", "log_min_duration_statement=1000"}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
}

func TestController_Reconcile_Postgres_WithSlowQueryThreshold_UsesConfiguredValue(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}
	c := New("main", &fakeStore{db: desired}, rt,
		WithPostgresCredentials(&PostgresCredentials{Username: "main", Password: "s3cret"}),
		WithSlowQueryThreshold(250),
	)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	wantCommand := []string{"postgres", "-c", "log_min_duration_statement=250"}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
}

func TestController_Reconcile_MySQL_SetsSlowQueryLogFlagsByDefault(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMySQL, Version: "8"}
	c := New("main", &fakeStore{db: desired}, rt, WithMySQLCredentials(&MySQLCredentials{
		Username: "main",
		Password: "s3cret",
	}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	wantCommand := []string{
		"--slow-query-log=1",
		"--long-query-time=1",
		"--slow-query-log-file=" + MySQLSlowQueryLogPath,
		"--log-output=FILE",
	}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
}

func TestController_Reconcile_MySQL_WithSlowQueryThreshold_ConvertsMsToSeconds(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMySQL, Version: "8"}
	c := New("main", &fakeStore{db: desired}, rt,
		WithMySQLCredentials(&MySQLCredentials{Username: "main", Password: "s3cret"}),
		WithSlowQueryThreshold(500),
	)

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	wantCommand := []string{
		"--slow-query-log=1",
		"--long-query-time=0.5",
		"--slow-query-log-file=" + MySQLSlowQueryLogPath,
		"--log-output=FILE",
	}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
}

func TestController_Reconcile_MariaDB_SetsSlowQueryLogFlagsByDefault(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineMariaDB, Version: "11"}
	c := New("main", &fakeStore{db: desired}, rt, WithMariaDBCredentials(&MariaDBCredentials{
		Username: "main",
		Password: "s3cret",
	}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}

	wantCommand := []string{
		"--slow-query-log=1",
		"--long-query-time=1",
		"--slow-query-log-file=" + MySQLSlowQueryLogPath,
		"--log-output=FILE",
	}
	if !reflect.DeepEqual(rt.lastCreateSpec.Command, wantCommand) {
		t.Errorf("database container Command = %v, want %v", rt.lastCreateSpec.Command, wantCommand)
	}
}

func boolPtr(v bool) *bool { return &v }

// A TLS container created before the ECDSA switch has no cert label: it is
// reprovisioned and replaced once, then left alone (level-triggered).
func TestController_Reconcile_TLS_LegacyCertContainerIsRotatedOnce(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("cache"), "redis:7", true)
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-cache")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	desired := &store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}
	c := New("cache", &fakeStore{db: desired}, rt, WithTLS(&TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("first Reconcile() error = %v", err)
	}
	if rt.execWithInputCalls != 1 {
		t.Fatalf("after first reconcile execWithInputCalls = %d, want 1 (certs rewritten)", rt.execWithInputCalls)
	}
	createsAfterRotation := rt.createCalls

	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("second Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "AlreadyRunning" {
		t.Errorf("second condition = %+v, want AlreadyRunning", cond)
	}
	if rt.execWithInputCalls != 1 || rt.createCalls != createsAfterRotation {
		t.Errorf("second reconcile must be a no-op, got execWithInputCalls=%d createCalls=%d (was %d)", rt.execWithInputCalls, rt.createCalls, createsAfterRotation)
	}
}

func TestPostgresNeedsPGDATA(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{{"16", false}, {"17.2", false}, {"18", true}, {"18.1-alpine", true}, {"19", true}, {"latest", false}, {"", false}}
	for _, tt := range tests {
		if got := PostgresNeedsPGDATA(tt.version); got != tt.want {
			t.Errorf("PostgresNeedsPGDATA(%q) = %v, want %v", tt.version, got, tt.want)
		}
	}
}

func TestDragonflyCommand(t *testing.T) {
	tests := []struct {
		threads string
		want    []string
	}{
		{"", []string{"--dbfilename", "dump"}},
		{"4", []string{"--dbfilename", "dump", "--proactor_threads", "4"}},
		{"0", []string{"--dbfilename", "dump"}},
		{"many", []string{"--dbfilename", "dump"}},
	}
	for _, tt := range tests {
		if got := dragonflyCommand(tt.threads, nil); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("dragonflyCommand(%q) = %v, want %v", tt.threads, got, tt.want)
		}
	}
}

func TestDragonflyAndKeyDBTLSCommandShape(t *testing.T) {
	m := &TLSMaterial{}
	wantDF := []string{"--dbfilename", "dump", "--tls", "--tls_cert_file", "/certs/tls.crt", "--tls_key_file", "/certs/tls.key", "--no_tls_on_admin_port"}
	if got := dragonflyCommand("", m); !reflect.DeepEqual(got, wantDF) {
		t.Errorf("dragonfly tls command = %v, want %v", got, wantDF)
	}
	wantKey := []string{"keydb-server", "/etc/keydb/keydb.conf", "--protected-mode", "no", "--tls-port", "6380", "--port", "0", "--tls-cert-file", "/certs/tls.crt", "--tls-key-file", "/certs/tls.key", "--tls-auth-clients", "no"}
	got, port := redisCommandAndPort(m, keydbServerBin)
	if !reflect.DeepEqual(got, wantKey) || port != redisTLSContainerPort {
		t.Errorf("keydb tls command = %v port %d, want %v", got, port, wantKey)
	}
	if cmd, p := redisCommandAndPort(nil, keydbServerBin); cmd != nil || p != redisContainerPort {
		t.Errorf("keydb plain = %v %d, want nil %d", cmd, p, redisContainerPort)
	}
	if !ServerTLSEngine(store.EngineDragonfly) {
		t.Error("dragonfly must be a TLS engine")
	}
	if p, ok := TLSContainerPort(store.EngineDragonfly); !ok || p != redisContainerPort {
		t.Errorf("dragonfly tls port = %d %v, want %d", p, ok, redisContainerPort)
	}
}

// An agent older than the labels field reports no labels: a running TLS
// container is adopted, while real labels that disagree still recreate it.
func TestController_Reconcile_TLS_LabelsAbsentAdoptsRunningContainer(t *testing.T) {
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-cache")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	tests := []struct {
		name    string
		labels  map[string]string
		wantNew bool
	}{
		{name: "no labels at all keeps the container", labels: nil, wantNew: false},
		{name: "labels present without the tls marker recreates", labels: map[string]string{"other": "x"}, wantNew: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := newFakeRuntime()
			desired := &store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}
			c := New("cache", &fakeStore{db: desired}, rt, WithTLS(&TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}))
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatalf("first Reconcile() error = %v", err)
			}
			before := rt.createCalls
			rt.mu.Lock()
			rt.containers[containerName("cache")].Labels = tt.labels
			rt.containers[containerName("cache")].LabelsUnknown = len(tt.labels) == 0
			rt.mu.Unlock()
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatalf("second Reconcile() error = %v", err)
			}
			if (rt.createCalls > before) != tt.wantNew {
				t.Errorf("createCalls %d -> %d, recreated want %v", before, rt.createCalls, tt.wantNew)
			}
		})
	}
}

func TestController_Reconcile_Postgres_Alpine_ReissuesKeyForItsUID(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), ImageRef(store.EnginePostgres, "16-alpine"), true)
	rt.containers[containerName("main")].Labels = map[string]string{tlsCertLabelKey: tlsCertLabelValue}
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-main")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16-alpine"}
	c := New("main", &fakeStore{db: desired}, rt, WithTLS(&TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}),
		WithPostgresCredentials(&PostgresCredentials{Username: "u", Password: "p"}))

	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	tr := tar.NewReader(bytes.NewReader(rt.lastExecInput))
	for {
		h, err := tr.Next()
		if err != nil {
			t.Fatalf("no %s in the archive: %v", tlsKeyFile, err)
		}
		if h.Name != tlsKeyFile {
			continue
		}
		if h.Mode != 0o600 || h.Uid != postgresAlpineUID || h.Gid != postgresAlpineUID {
			t.Errorf("key header = mode %o uid %d gid %d, want 0600 %d", h.Mode, h.Uid, h.Gid, postgresAlpineUID)
		}
		break
	}
	if got := rt.lastCreateSpec.Labels[tlsCertLabelKey]; got != tlsCertLabel(store.EnginePostgres, "16-alpine") {
		t.Errorf("label = %q", got)
	}
}

func TestController_Reconcile_ImageChangeWithUnknownLabelsReissuesKey(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), ImageRef(store.EnginePostgres, "16"), true)
	rt.containers[containerName("main")].LabelsUnknown = true
	certPEM, keyPEM, err := GenerateSelfSignedCert("db-main")
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16-alpine"}
	c := New("main", &fakeStore{db: desired}, rt, WithTLS(&TLSMaterial{CertPEM: certPEM, KeyPEM: keyPEM}),
		WithPostgresCredentials(&PostgresCredentials{Username: "u", Password: "p"}))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.execWithInputCalls != 1 {
		t.Errorf("execWithInputCalls = %d, want 1", rt.execWithInputCalls)
	}
}
