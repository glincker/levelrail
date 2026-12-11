package ingress

import (
	"errors"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

// net/http drops, without a response, any HTTP/1 request it reads after
// Shutdown, which every config load calls on the old server. So a load first
// parks new connections for the next server and lets the old one's pending
// connections deliver their request.

const (
	handoffWrapperName = "levelrail_handoff"
	handoffSeenName    = "levelrail_seen"
	acceptRetryDelay   = 50 * time.Millisecond
	drainPollInterval  = 5 * time.Millisecond
)

func init() {
	// ref: 3c4b09e20480
	caddy.RegisterModule(handoffWrapper{})
	caddy.RegisterModule(handoffSeen{})
}

var handoff = newHandoffState()

type handoffState struct {
	mu     sync.Mutex
	cond   *sync.Cond
	paused bool
	hubs   map[string]*handoffHub
	// pending holds connections handed to a server that have not sent a request yet.
	pending map[string]time.Time
}

// handoffHub is shared by every generation of one listen address.
type handoffHub struct {
	queue []net.Conn
	live  []*handoffListener
}

func newHandoffState() *handoffState {
	s := &handoffState{hubs: map[string]*handoffHub{}, pending: map[string]time.Time{}}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *handoffState) wrap(inner net.Listener) net.Listener {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := inner.Addr().Network() + "/" + inner.Addr().String()
	h := s.hubs[key]
	if h == nil {
		h = &handoffHub{}
		s.hubs[key] = h
	}
	l := &handoffListener{Listener: inner, state: s, hub: h, key: key}
	h.live = append(h.live, l)
	return l
}

// drain parks new connections and waits up to limit for pending ones to send a
// request; the returned func resumes delivery.
func (s *handoffState) drain(limit time.Duration) func() {
	s.mu.Lock()
	s.paused = true
	s.mu.Unlock()
	for deadline := time.Now().Add(limit); s.waiting(limit) && time.Now().Before(deadline); {
		time.Sleep(drainPollInterval)
	}
	return func() {
		s.mu.Lock()
		s.paused = false
		s.mu.Unlock()
		s.cond.Broadcast()
	}
}

// waiting ignores connections older than limit, so idle preconnects do not delay every load.
func (s *handoffState) waiting(limit time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for addr, at := range s.pending {
		if time.Since(at) >= limit {
			delete(s.pending, addr)
		}
	}
	return len(s.pending) > 0
}

func (s *handoffState) seen(remote string) {
	s.mu.Lock()
	delete(s.pending, remote)
	s.mu.Unlock()
}

type handoffListener struct {
	net.Listener
	state *handoffState
	hub   *handoffHub
	key   string

	// guarded by state.mu
	accepting bool
	closed    bool
	err       error
}

// newest reports whether l is the latest open generation that is serving.
func (l *handoffListener) newest() bool {
	for _, o := range slices.Backward(l.hub.live) {
		if o.accepting {
			return o == l
		}
	}
	return false
}

// Accept hands queued connections to the newest generation only.
func (l *handoffListener) Accept() (net.Conn, error) {
	s := l.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if !l.accepting {
		l.accepting = true
		go l.pump()
		s.cond.Broadcast()
	}
	for {
		switch {
		case l.closed:
			return nil, &net.OpError{Op: "accept", Net: l.Addr().Network(), Addr: l.Addr(), Err: net.ErrClosed}
		case l.err != nil:
			return nil, l.err
		case !s.paused && len(l.hub.queue) > 0 && l.newest():
			c := l.hub.queue[0]
			l.hub.queue = l.hub.queue[1:]
			s.pending[c.RemoteAddr().String()] = time.Now()
			return c, nil
		}
		s.cond.Wait()
	}
}

func (l *handoffListener) pump() {
	s := l.state
	for {
		c, err := l.Listener.Accept()
		s.mu.Lock()
		if err == nil {
			l.hub.queue = append(l.hub.queue, c)
			// A generation closed mid-accept with no successor must not strand it.
			l.closeOrphans()
		} else if errors.Is(err, net.ErrClosed) && !l.closed {
			l.err = err
		}
		done := l.closed || l.err != nil
		s.mu.Unlock()
		s.cond.Broadcast()
		if done {
			return
		}
		if err != nil {
			time.Sleep(acceptRetryDelay)
		}
	}
}

func (l *handoffListener) closeOrphans() {
	if len(l.hub.live) > 0 {
		return
	}
	for _, c := range l.hub.queue {
		_ = c.Close()
	}
	l.hub.queue = nil
}

// Close retires this generation; queued connections stay for the others.
func (l *handoffListener) Close() error {
	s := l.state
	s.mu.Lock()
	if !l.closed {
		l.closed = true
		l.hub.live = slices.DeleteFunc(l.hub.live, func(o *handoffListener) bool { return o == l })
		l.closeOrphans()
		if len(l.hub.live) == 0 && s.hubs[l.key] == l.hub {
			delete(s.hubs, l.key)
		}
	}
	s.mu.Unlock()
	s.cond.Broadcast()
	return l.Listener.Close()
}

type handoffWrapper struct{}

// CaddyModule returns the Caddy module information.
func (handoffWrapper) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "caddy.listeners." + handoffWrapperName, New: func() caddy.Module { return new(handoffWrapper) }}
}

// WrapListener implements caddy.ListenerWrapper.
func (handoffWrapper) WrapListener(l net.Listener) net.Listener { return handoff.wrap(l) }

type handoffSeen struct{}

// CaddyModule returns the Caddy module information.
func (handoffSeen) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers." + handoffSeenName, New: func() caddy.Module { return new(handoffSeen) }}
}

// ServeHTTP marks the connection as having delivered a request.
func (handoffSeen) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	handoff.seen(r.RemoteAddr)
	return next.ServeHTTP(w, r)
}

// withHandoff returns a copy of cfg whose HTTP servers take part in the handoff.
func withHandoff(cfg *Config) *Config {
	if cfg.reloadDrain <= 0 || cfg.Apps.HTTP == nil {
		return cfg
	}
	app := *cfg.Apps.HTTP
	app.Servers = make(map[string]*Server, len(cfg.Apps.HTTP.Servers))
	for name, srv := range cfg.Apps.HTTP.Servers {
		s := *srv
		// "tls" must follow, or Caddy wraps the TLS conn instead of the raw one.
		s.ListenerWrappers = []map[string]string{{"wrapper": handoffWrapperName}, {"wrapper": "tls"}}
		s.Routes = append([]Route{{Handle: []any{map[string]string{"handler": handoffSeenName}}}}, srv.Routes...)
		app.Servers[name] = &s
	}
	out := *cfg
	out.Apps.HTTP = &app
	return &out
}
