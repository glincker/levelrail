// Package simdocker is test support: an in-memory docker.Runtime that records
// every call and can cut the caller off at any one of them, so a test can
// restart a controller against the state the daemon was left in.
package simdocker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// ErrStopped is what every call returns from the stop point until Resume.
var ErrStopped = errors.New("simdocker: caller stopped")

// Call is one recorded runtime call.
type Call struct {
	N      int
	Method string
	// Target is the container, network, volume or prefix the call named.
	Target string
}

// String renders "3 Start app-web-1".
func (c Call) String() string { return fmt.Sprintf("%d %s %s", c.N, c.Method, c.Target) }

type container struct {
	state docker.ContainerState
	spec  docker.ContainerSpec
	exit  *docker.ExitState
}

// Runtime is the simulated daemon. Its state outlives a stopped caller.
type Runtime struct {
	mu         sync.Mutex
	containers map[string]*container // by name
	networks   map[string]docker.NetworkInfo
	attached   map[string]map[string]bool // network name to container IDs
	volumes    map[string]bool
	images     map[string][]docker.ImageInfo
	subs       map[chan docker.Event]bool
	calls      []Call
	nextID     int
	hostPort   int
	stopAt     int
	applyLast  bool
	stopped    bool
}

var (
	_ docker.Runtime            = (*Runtime)(nil)
	_ docker.ExitStateInspector = (*Runtime)(nil)
)

// Option configures a Runtime.
type Option func(*Runtime)

// WithHostPort publishes every port on p, so a probe can reach a test server.
func WithHostPort(p int) Option { return func(r *Runtime) { r.hostPort = p } }

// New returns an empty daemon.
func New(opts ...Option) *Runtime {
	// ref: 871cb7ebf681
	r := &Runtime{
		containers: map[string]*container{},
		networks:   map[string]docker.NetworkInfo{},
		attached:   map[string]map[string]bool{},
		volumes:    map[string]bool{},
		images:     map[string][]docker.ImageInfo{},
		subs:       map[chan docker.Event]bool{},
	}
	for _, o := range opts {
		o(r)
	}
	return r
}

// StopBefore cuts the caller off at call n (1 based) before it takes effect.
func (r *Runtime) StopBefore(n int) { r.arm(n, false) }

// StopAfter lets call n take effect and loses its answer.
func (r *Runtime) StopAfter(n int) { r.arm(n, true) }

func (r *Runtime) arm(n int, apply bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopAt, r.applyLast, r.stopped = n, apply, false
}

// Resume is the restarted caller: calls work again and the stop point is cleared.
func (r *Runtime) Resume() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopAt, r.stopped = 0, false
}

// Stopped reports whether the stop point was reached.
func (r *Runtime) Stopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped
}

// Calls returns the call log, including calls refused after the stop.
func (r *Runtime) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// Containers returns every container sorted by name, without logging a call.
func (r *Runtime) Containers() []docker.ContainerState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.listLocked("")
}

// AddImage makes a tag visible to ListImages.
func (r *Runtime) AddImage(repo string, img docker.ImageInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.images[repo] = append(r.images[repo], img)
}

// Crash exits a running container, as the daemon would on its own.
func (r *Runtime) Crash(name string, exitCode int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.containers[name]; c != nil {
		r.exitLocked(c, exitCode)
	}
}

// do records one call and runs effect unless the stop point forbids it.
func (r *Runtime) do(method, target string, effect func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(r.calls) + 1
	r.calls = append(r.calls, Call{N: n, Method: method, Target: target})
	if r.stopped {
		return ErrStopped
	}
	if r.stopAt != 0 && n >= r.stopAt {
		r.stopped = true
		if r.applyLast {
			_ = effect() // the answer is lost either way
		}
		return ErrStopped
	}
	return effect()
}

func (r *Runtime) byID(id string) *container {
	for _, c := range r.containers {
		if c.state.ID == id {
			return c
		}
	}
	return nil
}

func (r *Runtime) nameOf(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.byID(id); c != nil {
		return c.state.Name
	}
	return id
}

func (r *Runtime) listLocked(prefix string) []docker.ContainerState {
	var out []docker.ContainerState
	for name, c := range r.containers {
		if strings.HasPrefix(name, prefix) {
			out = append(out, c.state)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (r *Runtime) emitLocked(ev docker.Event) {
	ev.Time = time.Now()
	for ch := range r.subs {
		select {
		case ch <- ev:
		default: // reconcilers resync, a dropped event is allowed
		}
	}
}

func (r *Runtime) exitLocked(c *container, code int) {
	if !c.state.Running {
		return
	}
	c.state.Running, c.state.Ports = false, nil
	c.state.ConfiguredPorts = c.spec.Ports
	c.exit = &docker.ExitState{ExitCode: code, FinishedAt: time.Now()}
	r.emitLocked(docker.Event{Action: docker.EventDie, ContainerName: c.state.Name, ExitCode: code, HasExitCode: true})
}

// InspectByName implements docker.Runtime.
func (r *Runtime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	var out *docker.ContainerState
	err := r.do("InspectByName", name, func() error {
		if c := r.containers[name]; c != nil {
			s := c.state
			out = &s
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// InspectExitState implements docker.ExitStateInspector.
func (r *Runtime) InspectExitState(_ context.Context, name string) (*docker.ExitState, error) {
	var out *docker.ExitState
	err := r.do("InspectExitState", name, func() error {
		c := r.containers[name]
		if c == nil {
			return nil
		}
		s := docker.ExitState{Running: c.state.Running}
		if !s.Running && c.exit != nil {
			s = *c.exit
		}
		out = &s
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Create implements docker.Runtime.
func (r *Runtime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	var id string
	err := r.do("Create", spec.Name, func() error {
		if r.containers[spec.Name] != nil {
			return fmt.Errorf("simdocker: name %q is already in use", spec.Name)
		}
		r.nextID++
		id = "c" + strconv.Itoa(r.nextID)
		r.containers[spec.Name] = &container{spec: spec, state: docker.ContainerState{
			ID: id, Name: spec.Name, Image: spec.Image, Labels: spec.Labels,
			Created: time.Now(), ConfiguredPorts: spec.Ports,
		}}
		if spec.Network != nil {
			r.attachLocked(spec.Network.Name, id)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// Start implements docker.Runtime.
func (r *Runtime) Start(_ context.Context, id string) error {
	return r.do("Start", r.nameOf(id), func() error {
		c := r.byID(id)
		if c == nil {
			return fmt.Errorf("simdocker: no container %q", id)
		}
		if c.state.Running {
			return nil
		}
		ports, err := r.publishLocked(c)
		if err != nil {
			return err
		}
		c.state.Running, c.state.Ports, c.state.ConfiguredPorts, c.exit = true, ports, nil, nil
		r.emitLocked(docker.Event{Action: docker.EventStart, ContainerName: c.state.Name})
		return nil
	})
}

func (r *Runtime) publishLocked(c *container) ([]docker.PortBinding, error) {
	ports := slices.Clone(c.spec.Ports)
	for i := range ports {
		if r.hostPort != 0 {
			ports[i].HostPort = r.hostPort
			continue
		}
		if ports[i].HostPort == 0 {
			r.nextID++
			ports[i].HostPort = 30000 + r.nextID
			continue
		}
		for _, other := range r.containers {
			for _, held := range other.state.Ports {
				if other != c && held.HostPort == ports[i].HostPort {
					return nil, fmt.Errorf("simdocker: port is already allocated: %d", held.HostPort)
				}
			}
		}
	}
	return ports, nil
}

// Stop implements docker.Runtime.
func (r *Runtime) Stop(_ context.Context, id string, _ time.Duration) error {
	return r.do("Stop", r.nameOf(id), func() error {
		c := r.byID(id)
		if c == nil {
			return fmt.Errorf("simdocker: no container %q", id)
		}
		r.exitLocked(c, 0)
		return nil
	})
}

// Remove implements docker.Runtime.
func (r *Runtime) Remove(_ context.Context, id string, force bool) error {
	return r.do("Remove", r.nameOf(id), func() error {
		c := r.byID(id)
		if c == nil {
			return nil
		}
		if c.state.Running && !force {
			return fmt.Errorf("simdocker: container %q is running", c.state.Name)
		}
		r.exitLocked(c, 137)
		for _, ids := range r.attached {
			delete(ids, id)
		}
		delete(r.containers, c.state.Name)
		return nil
	})
}

// UpdateResources implements docker.Runtime.
func (r *Runtime) UpdateResources(_ context.Context, id string, res docker.Resources) error {
	return r.do("UpdateResources", r.nameOf(id), func() error {
		c := r.byID(id)
		if c == nil {
			return fmt.Errorf("simdocker: no container %q", id)
		}
		c.spec.Resources = &res
		return nil
	})
}

// ListByPrefix implements docker.Runtime.
func (r *Runtime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	var out []docker.ContainerState
	err := r.do("ListByPrefix", prefix, func() error {
		out = r.listLocked(prefix)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListImages implements docker.Runtime.
func (r *Runtime) ListImages(_ context.Context, repo string) ([]docker.ImageInfo, error) {
	var out []docker.ImageInfo
	err := r.do("ListImages", repo, func() error {
		out = slices.Clone(r.images[repo])
		sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// EnsureVolume implements docker.Runtime.
func (r *Runtime) EnsureVolume(_ context.Context, name string) error {
	return r.do("EnsureVolume", name, func() error {
		r.volumes[name] = true
		return nil
	})
}

// EnsureNetwork implements docker.Runtime.
func (r *Runtime) EnsureNetwork(_ context.Context, name string) (string, error) {
	var id string
	err := r.do("EnsureNetwork", name, func() error {
		info, ok := r.networks[name]
		if !ok {
			info = docker.NetworkInfo{ID: "net-" + name, Name: name}
			r.networks[name] = info
		}
		id = info.ID
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// RemoveNetwork implements docker.Runtime.
func (r *Runtime) RemoveNetwork(_ context.Context, name string) error {
	return r.do("RemoveNetwork", name, func() error {
		delete(r.networks, name)
		delete(r.attached, name)
		return nil
	})
}

// ListNetworksByPrefix implements docker.Runtime.
func (r *Runtime) ListNetworksByPrefix(_ context.Context, prefix string) ([]docker.NetworkInfo, error) {
	var out []docker.NetworkInfo
	err := r.do("ListNetworksByPrefix", prefix, func() error {
		for name, info := range r.networks {
			if strings.HasPrefix(name, prefix) {
				out = append(out, info)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Runtime) attachLocked(network, id string) {
	if r.attached[network] == nil {
		r.attached[network] = map[string]bool{}
	}
	r.attached[network][id] = true
}

// NetworkConnect implements docker.Runtime.
func (r *Runtime) NetworkConnect(_ context.Context, network, id string) error {
	return r.do("NetworkConnect", network+" "+r.nameOf(id), func() error {
		r.attachLocked(network, id)
		return nil
	})
}

// NetworkDisconnect implements docker.Runtime.
func (r *Runtime) NetworkDisconnect(_ context.Context, network, id string, _ bool) error {
	return r.do("NetworkDisconnect", network+" "+r.nameOf(id), func() error {
		delete(r.attached[network], id)
		return nil
	})
}

// Exec implements docker.Runtime: every command succeeds with no output.
func (r *Runtime) Exec(_ context.Context, id string, cmd []string) (io.ReadCloser, error) {
	return r.exec("Exec", id, cmd)
}

// ExecWithInput implements docker.Runtime and drains stdin.
func (r *Runtime) ExecWithInput(_ context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	if stdin != nil {
		if _, err := io.Copy(io.Discard, stdin); err != nil {
			return nil, fmt.Errorf("simdocker: read stdin: %w", err)
		}
	}
	return r.exec("ExecWithInput", id, cmd)
}

func (r *Runtime) exec(method, id string, cmd []string) (io.ReadCloser, error) {
	err := r.do(method, r.nameOf(id)+" "+strings.Join(cmd, " "), func() error {
		if c := r.byID(id); c == nil || !c.state.Running {
			return fmt.Errorf("simdocker: container %q is not running", id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader("")), nil
}

// Events implements docker.Runtime. Subscribing is not a logged step.
func (r *Runtime) Events(ctx context.Context) (<-chan docker.Event, <-chan error) {
	events := make(chan docker.Event, 64)
	errs := make(chan error)
	r.mu.Lock()
	r.subs[events] = true
	r.mu.Unlock()
	go func() {
		<-ctx.Done()
		r.mu.Lock()
		delete(r.subs, events)
		close(events)
		r.mu.Unlock()
		close(errs)
	}()
	return events, errs
}
