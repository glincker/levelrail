package cleanstop

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// EventWriter is the slice of the app event store the recorder writes.
type EventWriter interface {
	AddAppEvent(ctx context.Context, e store.AppEvent) error
}

// Policy holds the live settings the recorder reads.
type Policy struct {
	// Wait returns the seconds app's containers get before Docker kills them.
	Wait func(ctx context.Context, app string) int
	// UnhealthyWindow leaves out a stop this soon after a failed health check.
	UnhealthyWindow func(ctx context.Context) time.Duration
	// Inspect reads how a container ended, for a die event that never came. Nil skips the fallback.
	Inspect func(ctx context.Context, container string) (*docker.ExitState, error)
}

// killSlack covers the delay between a signal and its events.
const killSlack = 30 * time.Second

// A kill this much before the allowed wait was not Docker's: something else sent it.
const forcedSlack = time.Second

// An entry this old belongs to a stop whose last event never came.
const staleAfter = time.Hour

const (
	// maxOpen bounds the tracked containers, the least recently seen goes first.
	maxOpen = 1024
	// dieGrace is how long a stop waits for its die event before the container is inspected.
	dieGrace       = 5 * time.Second
	inspectTimeout = 10 * time.Second
)

type stopping struct {
	kills []time.Time
	// stopAt and dieAt arrive in either order: Docker 28 sends stop first.
	stopAt time.Time
	dieAt  time.Time
	seenAt time.Time
	code   int
	coded  bool
	oom    bool
	// done keeps a recorded stop from being recorded again, until the container starts or is killed anew.
	done bool
}

// signalled says a kill preceded the exit, which a crash does not have.
func (s *stopping) signalled() bool {
	return len(s.kills) > 0 && !s.kills[0].After(s.dieAt)
}

// Recorder turns Docker's kill, die and stop events into measured stops. It only reads events, nothing polls.
type Recorder struct {
	events EventWriter
	policy Policy
	logger *slog.Logger

	mu        sync.Mutex
	open      map[string]*stopping
	unhealthy map[string]time.Time
	// after schedules the inspect fallback.
	after func(time.Duration, func())
}

// NewRecorder records into events.
func NewRecorder(events EventWriter, policy Policy, logger *slog.Logger) *Recorder {
	// ref: af2214e0480e
	if logger == nil {
		logger = slog.Default()
	}
	return &Recorder{
		events: events, policy: policy, logger: logger, open: map[string]*stopping{}, unhealthy: map[string]time.Time{},
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) },
	}
}

// NoteHealth remembers a failing health check: a hung app that is restarted is killed for another reason.
func (r *Recorder) NoteHealth(container string, unhealthy bool, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if unhealthy {
		r.unhealthy[container] = at
	}
}

// ObserveStop takes one lifecycle event of app's container. The events of one stop may come in any order.
func (r *Recorder) ObserveStop(ctx context.Context, app string, ev docker.Event) {
	switch ev.Action {
	case docker.EventStart, docker.EventKill, docker.EventOOM, docker.EventDie, docker.EventStop:
	default:
		return
	}
	name := ev.ContainerName
	r.mu.Lock()
	r.sweep(ev.Time)
	s := r.open[name]
	if ev.Action == docker.EventStart {
		delete(r.open, name)
		r.mu.Unlock()
		return
	}
	// A kill after a recorded stop begins another one.
	if s != nil && s.done && ev.Action == docker.EventKill && ev.Time.After(s.stopAt) {
		s = nil
	}
	if s == nil {
		s = r.track(name)
	}
	s.seenAt = ev.Time
	if s.done {
		r.mu.Unlock()
		return
	}
	complete := false
	switch ev.Action {
	case docker.EventKill:
		s.kills = append(s.kills, ev.Time)
		if len(s.kills) > 4 {
			s.kills = s.kills[1:]
		}
	case docker.EventOOM:
		s.oom = true
	case docker.EventDie:
		if !s.stopAt.IsZero() && ev.Time.Sub(s.stopAt) > killSlack {
			// Too late to be that stop's exit.
			s.stopAt = time.Time{}
		}
		s.dieAt, s.code, s.coded = ev.Time, ev.ExitCode, ev.HasExitCode
		// The stop came first, so this exit was asked for.
		complete = !s.stopAt.IsZero()
	case docker.EventStop:
		s.stopAt = ev.Time
		switch {
		case s.dieAt.IsZero():
			if r.policy.Inspect != nil {
				base := context.WithoutCancel(ctx)
				r.after(dieGrace, func() { r.inspect(base, app, name, s) })
			}
		case ev.Time.Sub(s.dieAt) <= killSlack:
			// Exit first: without a signal this is a crash that a later stop found.
			complete = s.signalled()
		}
	}
	if !complete {
		r.mu.Unlock()
		return
	}
	done := r.finish(name, s)
	r.mu.Unlock()
	r.record(ctx, app, name, done)
}

// track starts an entry for name, dropping the least recently seen one when full. The caller holds mu.
func (r *Recorder) track(name string) *stopping {
	if _, known := r.open[name]; !known && len(r.open) >= maxOpen {
		oldest := ""
		for n, s := range r.open {
			if oldest == "" || s.seenAt.Before(r.open[oldest].seenAt) {
				oldest = n
			}
		}
		delete(r.open, oldest)
	}
	s := &stopping{}
	r.open[name] = s
	return s
}

type finished struct {
	stopping
	unhealthyAt time.Time
}

// finish marks s recorded and takes what record needs. The caller holds mu.
func (r *Recorder) finish(name string, s *stopping) finished {
	s.done = true
	f := finished{stopping: *s, unhealthyAt: r.unhealthy[name]}
	delete(r.unhealthy, name)
	return f
}

// inspect stands in for a die event that did not arrive, while the container still exists.
func (r *Recorder) inspect(ctx context.Context, app, name string, s *stopping) {
	pending := func() bool { return r.open[name] == s && !s.done && s.dieAt.IsZero() }
	r.mu.Lock()
	ok := pending()
	r.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()
	state, err := r.policy.Inspect(ctx, name)
	if err != nil || state == nil || state.Running {
		return
	}
	r.mu.Lock()
	if !pending() {
		r.mu.Unlock()
		return
	}
	s.dieAt, s.code, s.coded = state.FinishedAt, state.ExitCode, true
	if s.dieAt.IsZero() {
		s.dieAt = s.stopAt
	}
	s.oom = s.oom || state.OOMKilled
	done := r.finish(name, s)
	r.mu.Unlock()
	r.record(ctx, app, name, done)
}

func (r *Recorder) record(ctx context.Context, app, name string, s finished) {
	// No exit code (an agent's event) or an out of memory kill says nothing about the stop signal.
	if !s.coded || s.oom {
		return
	}
	if !s.unhealthyAt.IsZero() && s.dieAt.Sub(s.unhealthyAt) <= r.policy.UnhealthyWindow(ctx) {
		return
	}
	wait := r.policy.Wait(ctx, app)
	st := Stop{App: app, Container: name, At: s.stopAt, Forced: s.code == 137, Seconds: -1, Wait: wait}
	for _, k := range s.kills {
		// The earliest signal that can belong to this stop; a reload signal long before does not.
		if d := s.dieAt.Sub(k); d >= 0 && d <= time.Duration(wait)*time.Second+killSlack {
			st.Seconds = d.Seconds()
			break
		}
	}
	if st.Forced && st.Seconds >= 0 && st.Seconds < float64(wait)-forcedSlack.Seconds() {
		return
	}
	// The measured wait beats the setting, which may have changed since the container was made.
	if st.Forced && st.Seconds >= 1 {
		st.Wait = int(math.Round(st.Seconds))
	}
	if err := r.events.AddAppEvent(context.WithoutCancel(ctx), st.Event()); err != nil {
		r.logger.Error("cleanstop: record stop failed", slog.String("name", app), slog.String("error", err.Error()))
	}
}

// sweep drops old entries, so containers that never send a stop do not pile up. The caller holds mu.
func (r *Recorder) sweep(now time.Time) {
	old := func(t time.Time) bool { return !t.IsZero() && now.Sub(t) > staleAfter }
	for name, s := range r.open {
		if old(s.seenAt) {
			delete(r.open, name)
		}
	}
	for name, at := range r.unhealthy {
		if old(at) {
			delete(r.unhealthy, name)
		}
	}
}
