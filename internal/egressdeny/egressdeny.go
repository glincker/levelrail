// Package egressdeny collects the connections an app's egress sidecar dropped.
package egressdeny

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// SetName is the ipset the sidecar adds every dropped destination to; AppLabelKey names the app on the sidecar.
const (
	SetName     = "levelrail_denied"
	SetName6    = "levelrail_denied6"
	AppLabelKey = appspec.ReservedLabelPrefix + "egress-app"
)

// Entry is one destination in the sidecar's drop set.
type Entry struct {
	Host    string
	Port    int
	Proto   string
	Packets int64
}

var addLine = regexp.MustCompile(`^add levelrail_denied6? (\S+),([a-z0-9]+):(\d+)(?:/\d+)?(?: .*?packets (\d+))?`)

// Parse reads `ipset save` output and keeps the add lines for the drop set.
func Parse(r io.Reader) []Entry {
	// ref: c5e3ab00ae96
	var out []Entry
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		m := addLine.FindStringSubmatch(strings.TrimSpace(sc.Text()))
		if m == nil {
			continue
		}
		port, _ := strconv.Atoi(m[3])
		e := Entry{Host: m[1], Port: port, Proto: m[2]}
		if m[4] != "" {
			e.Packets, _ = strconv.ParseInt(m[4], 10, 64)
		}
		out = append(out, e)
	}
	return out
}

// Runtime is the container surface the collector needs.
type Runtime interface {
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
	Exec(ctx context.Context, containerID string, cmd []string) (io.ReadCloser, error)
}

// Sink stores observations and enforces the retention bounds.
type Sink interface {
	RecordEgressDenials(ctx context.Context, app string, obs []store.EgressDenialObservation, now time.Time) ([]store.EgressDenialObservation, error)
	SweepEgressDenials(ctx context.Context, cutoff time.Time, maxRows int) error
}

// Settings are read on every pass so runtime setting changes apply live.
type Settings struct {
	RetentionHours func(context.Context) int
	MaxRows        func(context.Context) int
	AlertWindow    func(context.Context) time.Duration
	Interval       func(context.Context) time.Duration
}

// Collector turns the sidecars' drop sets into stored rows and new-host notices.
type Collector struct {
	RT       Runtime
	Sink     Sink
	Settings Settings
	// Notify is called once per app and host per alert window.
	Notify func(ctx context.Context, app string, o store.EgressDenialObservation)
	Log    *slog.Logger
	Now    func() time.Time

	mu    sync.Mutex
	last  map[string]int64
	alert map[string]time.Time
}

func (c *Collector) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// shouldAlert reports whether this app and host was not announced within window.
func (c *Collector) shouldAlert(app, host string, window time.Duration, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.alert == nil {
		c.alert = map[string]time.Time{}
	}
	key := app + "|" + host
	if at, ok := c.alert[key]; ok && now.Sub(at) < window {
		return false
	}
	c.alert[key] = now
	for k, at := range c.alert {
		if now.Sub(at) >= window {
			delete(c.alert, k)
		}
	}
	return true
}

// delta turns a cumulative packet count into the drops since the previous pass.
func (c *Collector) delta(key string, packets int64) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil {
		c.last = map[string]int64{}
	}
	prev, seen := c.last[key]
	c.last[key] = packets
	switch {
	case !seen, packets < prev:
		return max(packets, 1)
	default:
		return packets - prev
	}
}

// Collect reads every running sidecar once. Retention 0 collects nothing.
func (c *Collector) Collect(ctx context.Context) error {
	hours := c.Settings.RetentionHours(ctx)
	if hours <= 0 {
		return nil
	}
	now := c.now()
	sidecars, err := c.RT.ListByPrefix(ctx, "")
	if err != nil {
		return err
	}
	window := c.Settings.AlertWindow(ctx)
	seen := map[string]bool{}
	complete := true
	for _, sc := range sidecars {
		app := sc.Labels[AppLabelKey]
		if app == "" || !sc.Running {
			continue
		}
		entries, err := c.read(ctx, sc.ID)
		if err != nil {
			complete = false
			continue
		}
		obs := make([]store.EgressDenialObservation, 0, len(entries))
		for _, e := range entries {
			key := app + "|" + e.Host + "|" + strconv.Itoa(e.Port) + "|" + e.Proto
			seen[key] = true
			if d := c.delta(key, e.Packets); d > 0 {
				obs = append(obs, store.EgressDenialObservation{Host: e.Host, Port: e.Port, Proto: e.Proto, Count: d})
			}
		}
		fresh, err := c.Sink.RecordEgressDenials(ctx, app, obs, now)
		if err != nil {
			return err
		}
		for _, o := range fresh {
			if c.Notify != nil && c.shouldAlert(app, o.Host, window, now) {
				c.Notify(ctx, app, o)
			}
		}
	}
	if complete {
		c.prune(seen)
	}
	return c.Sink.SweepEgressDenials(ctx, now.Add(-time.Duration(hours)*time.Hour), c.Settings.MaxRows(ctx))
}

// prune forgets counters for destinations a full pass no longer saw, so the map cannot grow without bound.
func (c *Collector) prune(seen map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.last {
		if !seen[k] {
			delete(c.last, k)
		}
	}
}

// read runs ipset save in one sidecar. A sidecar from before the drop set existed exits nonzero and is skipped;
// one from before the IPv6 set existed still reports its IPv4 drops.
func (c *Collector) read(ctx context.Context, id string) ([]Entry, error) {
	entries, err := c.readSet(ctx, id, SetName)
	if err != nil {
		return nil, err
	}
	if more, err := c.readSet(ctx, id, SetName6); err == nil {
		entries = append(entries, more...)
	}
	return entries, nil
}

func (c *Collector) readSet(ctx context.Context, id, set string) ([]Entry, error) {
	rc, err := c.RT.Exec(ctx, id, []string{"ipset", "save", set})
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, 1<<20))
	var exitErr *docker.ExecExitError
	if err != nil && !errors.As(err, &exitErr) {
		return nil, err
	}
	if exitErr != nil {
		return nil, exitErr
	}
	return Parse(strings.NewReader(string(data))), nil
}

// Run collects on the interval setting until ctx ends.
func (c *Collector) Run(ctx context.Context) {
	for {
		if err := c.Collect(ctx); err != nil && c.Log != nil {
			c.Log.Warn("egress: collect denied connections failed", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(c.Settings.Interval(ctx)):
		}
	}
}
