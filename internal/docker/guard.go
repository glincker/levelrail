package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	dockerclient "github.com/moby/moby/client"
)

const (
	envBootTimeout = "APP_DOCKER_BOOT_TIMEOUT"
	envCallTimeout = "APP_DOCKER_CALL_TIMEOUT"

	defaultBootTimeout  = 10 * time.Second
	defaultCallTimeout  = 30 * time.Second
	breakerHold         = 2 * time.Second
	negotiateRetryFloor = 2 * time.Second
	negotiateRetryMax   = 30 * time.Second
)

// ErrDaemonUnresponsive is returned fast while a recent call to the daemon timed out.
var ErrDaemonUnresponsive = errors.New("docker: daemon is not responding")

// streamingPathMarkers are API paths whose response headers or completion can
// legitimately take long, so they are not bounded by the per-call deadline.
var streamingPathMarkers = []string{
	"/events", "/attach", "/wait", "/exec/", "/images/create", "/build",
	"/images/load", "/images/get", "/stop", "/restart", "/prune", "/archive", "/push",
	"/commit", "/export", "/stats", "/grpc", "/session",
}

func isTrue(v string) bool { return v == "1" || v == "true" }

const (
	envIdleConnTimeout     = "APP_DOCKER_IDLE_CONN_TIMEOUT"
	defaultIdleConnTimeout = 10 * time.Second
)

func envDuration(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return def
}

// guardTransport bounds the wait for response headers on non-streaming calls
// and fails fast while the daemon has recently stopped answering, so a hung
// daemon cannot pile callers up.
type guardTransport struct {
	base      http.RoundTripper
	timeout   time.Duration
	downUntil atomic.Int64
	downSince atomic.Int64
}

func (g *guardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	p := req.URL.Path
	if strings.HasSuffix(p, "/_ping") {
		if req.Context().Value(explicitPingKey{}) == nil && g.down() {
			return nil, ErrDaemonUnresponsive
		}
		return g.timed(req, min(g.timeout, defaultBootTimeout))
	}
	if strings.HasSuffix(p, "/logs") && isTrue(req.URL.Query().Get("follow")) {
		return g.base.RoundTrip(req)
	}
	for _, m := range streamingPathMarkers {
		if strings.Contains(p, m) {
			return g.base.RoundTrip(req)
		}
	}
	if g.down() {
		return nil, ErrDaemonUnresponsive
	}
	return g.timed(req, g.timeout)
}

func (g *guardTransport) down() bool { return time.Now().UnixNano() < g.downUntil.Load() }

// explicitPingKey marks a ping that must reach the daemon even while calls fail fast.
type explicitPingKey struct{}

// withExplicitPing sets a health or boot ping apart from the one the SDK sends by itself
// under a client-wide lock before every call until the API version is negotiated.
func withExplicitPing(ctx context.Context) context.Context {
	return context.WithValue(ctx, explicitPingKey{}, true)
}

func (g *guardTransport) timed(req *http.Request, d time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithCancel(req.Context())
	timer := time.AfterFunc(d, cancel)
	resp, err := g.base.RoundTrip(req.WithContext(ctx))
	if !timer.Stop() && req.Context().Err() == nil {
		now := time.Now()
		g.downUntil.Store(now.Add(breakerHold).UnixNano())
		g.downSince.CompareAndSwap(0, now.UnixNano())
		cancel()
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil, fmt.Errorf("%w: no response within %s", ErrDaemonUnresponsive, d)
	}
	if err != nil {
		cancel()
		return nil, err
	}
	g.downUntil.Store(0)
	g.downSince.Store(0)
	resp.Body = &closeCancel{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

// unresponsiveSince is when the daemon first stopped answering, zero while it answers.
func (g *guardTransport) unresponsiveSince() time.Time {
	n := g.downSince.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

type closeCancel struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *closeCancel) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

// negotiator is the slice of the SDK client that API version negotiation needs.
type negotiator interface {
	Ping(ctx context.Context, options dockerclient.PingOptions) (dockerclient.PingResult, error)
}

// negotiateUpFront negotiates the API version once with a bounded wait. If
// the daemon does not answer it keeps retrying in the background until it
// does or stop is closed, instead of the SDK's lazy negotiation that holds a
// client-wide lock during the ping.
func negotiateUpFront(n negotiator, boot time.Duration, stop <-chan struct{}) {
	try := func() error {
		ctx, cancel := context.WithTimeout(withExplicitPing(context.Background()), boot)
		defer cancel()
		// A plain ping first: the negotiating one holds the client-wide lock until it is answered.
		if _, err := n.Ping(ctx, dockerclient.PingOptions{}); err != nil {
			return err
		}
		_, err := n.Ping(ctx, dockerclient.PingOptions{NegotiateAPIVersion: true})
		return err
	}
	err := try()
	if err == nil {
		return
	}
	slog.Warn("docker: daemon did not answer API version negotiation, retrying in background",
		slog.Duration("timeout", boot), slog.String("error", err.Error()))
	go func() {
		wait := negotiateRetryFloor
		for {
			select {
			case <-stop:
				return
			case <-time.After(wait):
			}
			if try() == nil {
				slog.Info("docker: daemon is answering, API version negotiated")
				return
			}
			wait = min(wait*2, negotiateRetryMax)
		}
	}()
}
