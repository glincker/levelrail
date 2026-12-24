package ingress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

const deployHoldHandlerName = "levelrail_deploy_hold"

func init() {
	caddy.RegisterModule(deployHoldModule{})
}

// deployHold is one app's pause between the old release stopping and the next one serving.
type deployHold struct {
	released chan struct{}
	dial     string
	deadline time.Time
	stopped  bool
	probing  bool
	// gen counts the stops inside this pause; a pass or probe from an earlier one is stale.
	gen     int
	waiting int
	max     int
}

// DeployHolds tracks which apps have their requests paused by a stop-first
// deploy. Every pause ends at its deadline, so a slow start cannot pile up requests.
type DeployHolds struct {
	mu    sync.Mutex
	holds map[string]*deployHold
	// last keeps the dial a finished hold moved to, for connections still on the config that only holds.
	last map[string]string
	now  func() time.Time
	// answers reports whether a backend takes connections; replaced in tests.
	answers func(dial string) bool
}

// NewDeployHolds builds an empty tracker.
func NewDeployHolds() *DeployHolds {
	return &DeployHolds{holds: map[string]*deployHold{}, last: map[string]string{}, now: time.Now, answers: backendAnswers}
}

var defaultDeployHolds = NewDeployHolds()

// DefaultDeployHolds is the tracker the edge handler reads.
func DefaultDeployHolds() *DeployHolds { return defaultDeployHolds }

// Begin pauses app's requests for at most window, with at most limit of them
// waiting. A live pause keeps its first deadline, so retries never extend it,
// but a release found before this stop no longer ends it.
func (d *DeployHolds) Begin(app string, window time.Duration, limit int) {
	if window <= 0 || limit <= 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	delete(d.last, app)
	if h := d.holds[app]; h != nil && now.Before(h.deadline) {
		h.gen++
		h.stopped, h.probing, h.dial = false, false, ""
		return
	}
	d.holds[app] = &deployHold{released: make(chan struct{}), deadline: now.Add(window), max: limit}
}

// Stopped marks the old release gone. Until then a routing pass may still see
// the old backend, and must not release requests onto it.
func (d *DeployHolds) Stopped(app string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if h := d.holds[app]; h != nil {
		h.stopped = true
	}
}

// Active reports whether app's requests are paused right now.
func (d *DeployHolds) Active(app string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	h := d.holds[app]
	return h != nil && d.now().Before(h.deadline)
}

// DeployHoldPass is the set of pauses a routing pass may end: those whose old
// release was already gone when the pass began reading container state.
type DeployHoldPass struct {
	d     *DeployHolds
	holds map[string]passHold
}

type passHold struct {
	h   *deployHold
	gen int
}

// BeginPass captures the pauses a routing pass starting now may end, and
// drops those past their deadline.
func (d *DeployHolds) BeginPass() DeployHoldPass {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := DeployHoldPass{d: d, holds: map[string]passHold{}}
	now := d.now()
	for app, h := range d.holds {
		if !now.Before(h.deadline) {
			delete(d.holds, app)
			continue
		}
		if h.stopped {
			p.holds[app] = passHold{h: h, gen: h.gen}
		}
	}
	return p
}

// Has reports whether app was paused with its old release gone when the pass began.
func (p DeployHoldPass) Has(app string) bool { return p.holds[app].h != nil }

// Release sends app's waiting requests to dial once it answers. A restored
// release is running before it listens, so running alone does not end the pause.
func (p DeployHoldPass) Release(app, dial string) {
	h, gen := p.holds[app].h, p.holds[app].gen
	if h == nil || dial == "" {
		return
	}
	p.d.mu.Lock()
	defer p.d.mu.Unlock()
	if p.d.holds[app] != h || h.gen != gen {
		return
	}
	h.dial = dial
	if !h.probing {
		h.probing = true
		go p.d.finish(app, h, gen)
	}
}

const (
	deployHoldProbeEvery  = 250 * time.Millisecond
	deployHoldProbeSettle = 250 * time.Millisecond
)

// finish ends h when its newest dial answers, and gives up at the deadline.
func (d *DeployHolds) finish(app string, h *deployHold, gen int) {
	for {
		d.mu.Lock()
		dial, current := h.dial, d.holds[app] == h && h.gen == gen
		if current && !d.now().Before(h.deadline) {
			delete(d.holds, app)
			current = false
		}
		d.mu.Unlock()
		if !current {
			return
		}
		if d.answers(dial) {
			d.mu.Lock()
			if h.dial == dial && d.holds[app] == h && h.gen == gen {
				delete(d.holds, app)
				d.last[app] = dial
				close(h.released)
				d.mu.Unlock()
				return
			}
			d.mu.Unlock()
		}
		time.Sleep(deployHoldProbeEvery)
	}
}

// backendAnswers connects and checks the connection stays open: Docker's port
// proxy accepts for a container that is not listening yet, then hangs up.
func backendAnswers(dial string) bool {
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(context.Background(), "tcp", dial)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(deployHoldProbeSettle))
	_, err = conn.Read(make([]byte, 1))
	var timeout net.Error
	return err == nil || (errors.As(err, &timeout) && timeout.Timeout())
}

var (
	errDeployHoldExpired = errors.New("the app did not come back within the deploy hold")
	errDeployHoldFull    = errors.New("too many requests are already waiting for this deploy")
)

// wait blocks while app is paused. held is false when there was no pause.
func (d *DeployHolds) wait(ctx context.Context, app string) (dial string, held bool, err error) {
	d.mu.Lock()
	h := d.holds[app]
	now := d.now()
	if h == nil || !now.Before(h.deadline) {
		d.mu.Unlock()
		return "", false, nil
	}
	if h.waiting >= h.max {
		d.mu.Unlock()
		return "", true, errDeployHoldFull
	}
	h.waiting++
	left := h.deadline.Sub(now)
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		h.waiting--
		d.mu.Unlock()
	}()

	timer := time.NewTimer(left)
	defer timer.Stop()
	select {
	case <-h.released:
		return h.dial, true, nil
	case <-timer.C:
		return "", true, errDeployHoldExpired
	case <-ctx.Done():
		return "", true, ctx.Err()
	}
}

func (d *DeployHolds) lastDial(app string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.last[app]
}

// DeployHoldRoute pauses a proxy route while its app is between two releases.
type DeployHoldRoute struct {
	App string
	// Only marks a route with no backend at all: it waits, or answers 503.
	Only bool
}

// DeployHoldHandler is the wire shape of the levelrail_deploy_hold handler.
type DeployHoldHandler struct {
	Handler string  `json:"handler"`
	App     string  `json:"app"`
	Only    bool    `json:"only,omitempty"`
	Resume  []Route `json:"resume"`
}

// insert puts the pause right in front of the route's reverse proxy, behind
// every access check. Paused requests resume on a copy of that proxy whose
// backend is the new release, since the loaded config still names the old one.
func (r *DeployHoldRoute) insert(handle []any) []any {
	if r == nil || len(handle) == 0 {
		return handle
	}
	last := len(handle) - 1
	rp, ok := handle[last].(ReverseProxyHandler)
	if !ok {
		return handle
	}
	resume := rp
	resume.Upstreams = nil
	resume.DynamicUpstreams = &AppUpstreams{Source: appUpstreamsSourceName, App: r.App}
	hold := DeployHoldHandler{Handler: deployHoldHandlerName, App: r.App, Only: r.Only, Resume: []Route{{Handle: []any{resume}}}}
	out := append([]any{}, handle[:last]...)
	if r.Only {
		return append(out, hold)
	}
	return append(out, hold, rp)
}

// deployHoldModule (http.handlers.levelrail_deploy_hold) waits out a
// stop-first deploy instead of failing the request.
type deployHoldModule struct {
	App    string              `json:"app"`
	Only   bool                `json:"only,omitempty"`
	Resume caddyhttp.RouteList `json:"resume,omitempty"`
}

func (deployHoldModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers." + deployHoldHandlerName,
		New: func() caddy.Module { return new(deployHoldModule) },
	}
}

func (m *deployHoldModule) Provision(ctx caddy.Context) error {
	if m.App == "" || len(m.Resume) == 0 {
		return errors.New("deploy hold needs an app and a resume chain")
	}
	return m.Resume.Provision(ctx)
}

func (m *deployHoldModule) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	dial, held, err := defaultDeployHolds.wait(r.Context(), m.App)
	if err != nil {
		return caddyhttp.Error(http.StatusServiceUnavailable, err)
	}
	if !held {
		if !m.Only {
			return next.ServeHTTP(w, r)
		}
		if dial = defaultDeployHolds.lastDial(m.App); dial == "" {
			return caddyhttp.Error(http.StatusServiceUnavailable, errDeployHoldExpired)
		}
	}
	caddyhttp.SetVar(r.Context(), stableDialVar, dial)
	return m.Resume.Compile(next).ServeHTTP(w, r)
}

var (
	_ caddy.Provisioner           = (*deployHoldModule)(nil)
	_ caddyhttp.MiddlewareHandler = (*deployHoldModule)(nil)
)
