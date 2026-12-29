package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbprovision"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
)

// EnvCrashLoopRestarts is how many container restarts inside the ready window count as a crash loop.
const EnvCrashLoopRestarts = "APP_DB_CRASH_LOOP_RESTARTS"

const (
	defaultCrashLoopRestarts = 3
	crashTailLines           = 30
)

// logTailer is what the local Docker client offers for reading a container's last output.
type logTailer interface {
	TailLogs(ctx context.Context, name string, lines int) (string, error)
}

// WithCrashLoopSettings supplies the live crash loop threshold and window, so a
// settings change applies on the next pass. Without it the env seeds are read.
func WithCrashLoopSettings(fn func() (restarts int, window time.Duration)) Option {
	return func(c *Controller) { c.crashLoopLive = fn }
}

func (c *Controller) crashLoopThreshold() int {
	if c.crashLoopLive != nil {
		if n, _ := c.crashLoopLive(); n > 0 {
			return n
		}
	}
	if n, err := strconv.Atoi(os.Getenv(EnvCrashLoopRestarts)); err == nil && n > 0 {
		return n
	}
	return defaultCrashLoopRestarts
}

// crashLoopReasons are the not-ready reasons where the container's own output explains the stop.
func crashLoopReasons(reason string) bool {
	switch reason {
	case "VanishedAfterStart", reasonNotAccepting, dbprovision.ReasonCrashLoop:
		return true
	}
	return false
}

// restartsOf reads the container's restart count, 0 when the runtime cannot report it.
func (c *Controller) restartsOf(ctx context.Context, name string) int {
	insp, ok := c.runtime.(docker.ExitStateInspector)
	if !ok {
		return 0
	}
	st, err := insp.InspectExitState(ctx, name)
	if err != nil || st == nil {
		return 0
	}
	return st.RestartCount
}

// captureCrash records the container's last output and exit facts on the attempt.
func (c *Controller) captureCrash(ctx context.Context) {
	target := containerName(c.dbName)
	info := dbprovision.CrashInfo{}
	if insp, ok := c.runtime.(docker.ExitStateInspector); ok {
		if st, err := insp.InspectExitState(ctx, target); err == nil && st != nil {
			info.ExitCode, info.OOMKilled, info.Restarts = st.ExitCode, st.OOMKilled, st.RestartCount
		}
	}
	if lt, ok := c.runtime.(logTailer); ok {
		tail, err := lt.TailLogs(ctx, target, crashTailLines)
		if err != nil {
			slog.Warn("database: read crash output failed", slog.String("database", c.dbName), slog.String("error", err.Error()))
		}
		info.Tail = tail
	}
	if info.Tail == "" && info.ExitCode == 0 && !info.OOMKilled {
		return
	}
	c.prov.LogTail(info)
}

// crashLoopResult stops the wait early when the container keeps restarting; ok is false when it does not.
func (c *Controller) crashLoopResult(ctx context.Context, target string) (reconcile.Result, bool) {
	n := c.restartsOf(ctx, target)
	if n < c.crashLoopThreshold() {
		return reconcile.Result{}, false
	}
	err := fmt.Errorf("the database container restarted %d times while starting", n)
	if line := c.crashOutput(ctx, target); line != "" {
		err = fmt.Errorf("%w. Last output: %s", err, line)
	}
	return notReady(dbprovision.ReasonCrashLoop, err), true
}

// unstableResult withholds Ready from a container the daemon restarted moments ago, for passes with no port probe.
func (c *Controller) unstableResult(ctx context.Context, target string) (reconcile.Result, bool) {
	insp, ok := c.runtime.(docker.ExitStateInspector)
	if !ok {
		return reconcile.Result{}, false
	}
	st, err := insp.InspectExitState(ctx, target)
	if err != nil || st == nil {
		return reconcile.Result{}, false
	}
	now, window := c.clock(), c.crashLoopWindow()
	recent := c.shared.restartsWithin(c.dbName, st.RestartCount, now, window)
	if st.RestartCount == 0 || st.StartedAt.IsZero() || now.Sub(st.StartedAt) >= window {
		return reconcile.Result{}, false
	}
	res := notReady("Starting", errors.New("the database container just restarted and has not stayed up yet"))
	if recent >= c.crashLoopThreshold() {
		msg := fmt.Errorf("the database container restarted %d times within %s", recent, window)
		if line := c.crashOutput(ctx, target); line != "" {
			msg = fmt.Errorf("%w. Last output: %s", msg, line)
		}
		res = notReady(dbprovision.ReasonCrashLoop, msg)
	}
	res.RequeueAfter = durationFromEnv(EnvReadyProbeInterval, defaultReadyProbe)
	return res, true
}

type restartSample struct {
	at    time.Time
	total int
}

// restartsWithin returns how many of the daemon's total restarts were seen inside the window, at least one.
func (s *SharedState) restartsWithin(name string, total int, now time.Time, window time.Duration) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.restarts[name][:0]
	for _, r := range s.restarts[name] {
		// A lower total means a new container, so older counts no longer compare.
		if now.Sub(r.at) < window && r.total <= total {
			kept = append(kept, r)
		}
	}
	kept = append(kept, restartSample{at: now, total: total})
	s.restarts[name] = kept
	return max(1, total-kept[0].total)
}

// EnvCrashLoopWindow is how long quick crashes are counted, in seconds.
const EnvCrashLoopWindow = "APP_DB_CRASH_LOOP_WINDOW_SECONDS" //nolint:gosec // env var name

const (
	defaultCrashLoopWindow = 60 * time.Second
	crashBackoffBase       = 10 * time.Second
	crashBackoffMax        = 5 * time.Minute
)

// crashRecord counts restarts of a stopped container inside the window and
// holds the exponential back-off that keeps the reconciler from redeploying every pass.
type crashRecord struct {
	times []time.Time
	until time.Time
}

// crashGate runs before the reconciler restarts a stopped container. Past the
// threshold it reports CrashLoop with the last log line and waits longer each time.
func (c *Controller) crashGate(ctx context.Context, target string) (reconcile.Result, bool) {
	now := c.clock()
	window := c.crashLoopWindow()
	n, wait := c.shared.noteCrash(c.dbName, now, window, c.crashLoopThreshold())
	if n < c.crashLoopThreshold() {
		return reconcile.Result{}, false
	}
	if wait <= 0 {
		return reconcile.Result{}, false
	}
	line := c.crashOutput(ctx, target)
	res := notReady(dbprovision.ReasonCrashLoop, fmt.Errorf("the database container exited %d times within %s; retrying in %s. Last output: %s", n, window, wait.Round(time.Second), line))
	res.RequeueAfter = wait
	return res, true
}

func (c *Controller) crashLoopWindow() time.Duration {
	if c.crashLoopLive != nil {
		if _, w := c.crashLoopLive(); w > 0 {
			return w
		}
	}
	return durationFromEnv(EnvCrashLoopWindow, defaultCrashLoopWindow)
}

// crashOutput is the line of the container's output that best explains why it stopped.
func (c *Controller) crashOutput(ctx context.Context, target string) string {
	exitCode, oom := 0, false
	if insp, ok := c.runtime.(docker.ExitStateInspector); ok {
		if st, err := insp.InspectExitState(ctx, target); err == nil && st != nil {
			exitCode, oom = st.ExitCode, st.OOMKilled
		}
	}
	tail := ""
	if lt, ok := c.runtime.(logTailer); ok {
		tail, _ = lt.TailLogs(ctx, target, crashTailLines)
	}
	return dbprovision.CauseLine(tail, exitCode, oom)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// noteCrash records one restart and returns the count in the window plus how
// long to hold off. A zero wait means the next restart may go ahead now.
func (s *SharedState) noteCrash(name string, now time.Time, window time.Duration, threshold int) (int, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.crashes[name]
	if r == nil {
		r = &crashRecord{}
		s.crashes[name] = r
	}
	if now.Before(r.until) {
		return len(r.times), r.until.Sub(now)
	}
	kept := r.times[:0]
	for _, t := range r.times {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	r.times = append(kept, now)
	over := len(r.times) - threshold
	if over < 0 {
		return len(r.times), 0
	}
	wait := crashBackoffBase << min(over, 6)
	wait = min(wait, crashBackoffMax)
	r.until = now.Add(wait)
	return len(r.times), wait
}
