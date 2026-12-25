package imagejob

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// fakeRuntime runs one container that stays up until it is stopped, or exits at once with exit.
type fakeRuntime struct {
	docker.Runtime
	exit      *docker.ExitState
	lines     []string
	createErr error
	startErr  error

	mu        sync.Mutex
	spec      docker.ContainerSpec
	networks  map[string]bool
	container bool
	stopped   chan struct{}
	stopOnce  sync.Once
}

func newFakeRuntime(exit *docker.ExitState, lines ...string) *fakeRuntime {
	return &fakeRuntime{exit: exit, lines: lines, networks: map[string]bool{}, stopped: make(chan struct{})}
}

func (f *fakeRuntime) EnsureNetwork(_ context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.networks[name] = true
	return name, nil
}

func (f *fakeRuntime) RemoveNetwork(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.networks, name)
	return nil
}

func (f *fakeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spec = spec
	if f.createErr != nil {
		return "", f.createErr
	}
	f.container = true
	return "c1", nil
}

func (f *fakeRuntime) Start(context.Context, string) error { return f.startErr }

func (f *fakeRuntime) Stop(context.Context, string, time.Duration) error {
	f.stopOnce.Do(func() { close(f.stopped) })
	return nil
}

func (f *fakeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.container {
		return nil, nil
	}
	return &docker.ContainerState{ID: "c1", Name: name}, nil
}

func (f *fakeRuntime) RemoveWithVolumes(context.Context, string, bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.container = false
	return nil
}

func (f *fakeRuntime) InspectExitState(context.Context, string) (*docker.ExitState, error) {
	if f.exit != nil {
		return f.exit, nil
	}
	return &docker.ExitState{Running: true}, nil
}

func (f *fakeRuntime) Logs(ctx context.Context, _ string, _ bool, _ time.Time) (<-chan docker.LogLine, <-chan error) {
	out, errs := make(chan docker.LogLine), make(chan error, 1)
	go func() {
		defer close(out)
		for _, l := range f.lines {
			out <- docker.LogLine{Stream: "stdout", Message: l}
		}
		if f.exit == nil {
			select {
			case <-f.stopped:
			case <-ctx.Done():
			}
		}
	}()
	return out, errs
}

func testSpec() Spec {
	return Spec{Name: "lr-imgjob-1", Image: "alpine@sha256:x", Command: []string{"sh", "-c", "true"}, MemoryBytes: 64 << 20, NanoCPUs: 5e8,
		Timeout: time.Minute, PullTimeout: time.Minute, OutputBytes: 1 << 10, Mask: secretmask.New()}
}

func runJob(ctx context.Context, f *fakeRuntime, spec Spec, save SaveFunc) Result {
	if save == nil {
		save = func(context.Context, Progress) error { return nil }
	}
	return Runner{Runtime: f, Logger: slog.New(slog.DiscardHandler), Poll: time.Millisecond}.Run(ctx, spec, save)
}

func TestRunResults(t *testing.T) {
	cancelled, cancel := context.WithCancelCause(context.Background())
	cancel(ErrCancelled)
	for _, tt := range []struct {
		name    string
		ctx     context.Context
		runtime *fakeRuntime
		timeout time.Duration
		save    SaveFunc
		status  string
		exit    int
	}{
		{name: "succeeds", runtime: newFakeRuntime(&docker.ExitState{}), status: store.ImageJobSucceeded},
		{name: "fails with its code", runtime: newFakeRuntime(&docker.ExitState{ExitCode: 7}), status: store.ImageJobFailed, exit: 7},
		{name: "out of memory", runtime: newFakeRuntime(&docker.ExitState{ExitCode: 137, OOMKilled: true}), status: store.ImageJobFailed, exit: 137},
		{name: "times out", runtime: newFakeRuntime(nil), timeout: 5 * time.Millisecond, status: store.ImageJobTimedOut, exit: -1},
		{name: "is cancelled", ctx: cancelled, runtime: newFakeRuntime(nil), status: store.ImageJobCancelled, exit: -1},
		{name: "loses its record", runtime: newFakeRuntime(nil), save: func(context.Context, Progress) error { return ErrGone }, status: store.ImageJobCancelled, exit: -1},
		{name: "cannot be created", runtime: &fakeRuntime{createErr: errors.New("pull failed"), networks: map[string]bool{}}, status: store.ImageJobFailed, exit: -1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, spec := tt.ctx, testSpec()
			if ctx == nil {
				ctx = context.Background()
			}
			if tt.timeout > 0 {
				spec.Timeout = tt.timeout
			}
			res := runJob(ctx, tt.runtime, spec, tt.save)
			if res.Status != tt.status {
				t.Fatalf("result = %+v, want status %s", res, tt.status)
			}
			if tt.exit < 0 != (res.ExitCode == nil) || res.ExitCode != nil && *res.ExitCode != tt.exit {
				t.Fatalf("exit code = %v, want %d", res.ExitCode, tt.exit)
			}
			if tt.runtime.container || len(tt.runtime.networks) != 0 {
				t.Fatalf("left behind: container %v, networks %v", tt.runtime.container, tt.runtime.networks)
			}
		})
	}
}

func TestRunContainerIsIsolated(t *testing.T) {
	f := newFakeRuntime(&docker.ExitState{})
	runJob(context.Background(), f, testSpec(), nil)
	s := f.spec
	if !s.ForcePull || s.NetworkMode != s.Name || s.Network == nil || s.Network.Name != s.Name {
		t.Fatalf("spec = %+v, want a fresh pull and its own network", s)
	}
	if len(s.Volumes)+len(s.BindMounts)+len(s.Ports)+len(s.Devices)+len(s.CapAdd) != 0 {
		t.Fatalf("spec reaches the host: %+v", s)
	}
	if s.Resources == nil || s.Resources.MemoryBytes != 64<<20 || s.Resources.NanoCPUs != 5e8 {
		t.Fatalf("resources = %+v", s.Resources)
	}
}

func TestRunOutputIsMaskedAndCut(t *testing.T) {
	const secret = "very-secret-value"
	f := newFakeRuntime(&docker.ExitState{}, "token "+secret, strings.Repeat("a", 60), strings.Repeat("b", 60))
	spec := testSpec()
	spec.Mask.Add(secret)
	res := runJob(context.Background(), f, spec, nil)
	if strings.Contains(res.Output, secret) || !strings.HasPrefix(res.Output, "token ") || res.OutputStart != 0 {
		t.Fatalf("output = %q", res.Output)
	}
	full := res.Output

	spec.OutputBytes = 40
	res = runJob(context.Background(), newFakeRuntime(&docker.ExitState{}, f.lines...), spec, nil)
	if len(res.Output) != 40 || res.OutputStart != int64(len(full)-40) || !strings.HasSuffix(full, res.Output) {
		t.Fatalf("cut output = %q from %d", res.Output, res.OutputStart)
	}

	f = newFakeRuntime(nil)
	f.startErr = errors.New("exec: " + secret + " not found")
	spec.OutputBytes = 1 << 10
	res = runJob(context.Background(), f, spec, nil)
	if strings.Contains(res.Output+res.Reason, secret) || !strings.Contains(res.Output, "not found") {
		t.Fatalf("start failure = %+v", res)
	}
}
