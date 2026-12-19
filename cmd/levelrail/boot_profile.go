package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/profile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const loopbackAgentAddr = "127.0.0.1:9443"

// profileRetention is the metrics and log retention the active profile sets when no retention env var does.
var profileRetention time.Duration

// resolveServerProfile picks the profile from env, then the saved choice, and
// records it before any subsystem reads it.
func resolveServerProfile(ctx context.Context, db *store.DB, logger *slog.Logger) {
	lazyWakeSettings.Store(runtimesettings.New(db, os.LookupEnv))
	saved, err := db.GetServerProfile(ctx)
	if err != nil {
		logger.Warn("server profile unreadable, using standard", slog.String("error", err.Error()))
	}
	p, src := profile.Resolve(os.LookupEnv, saved.Profile)
	profile.SetActive(p, src)
	seedMinimalEnv(p, logger)
	profileRetention = profile.Retention(p, diskTotalBytes(dataDirFromEnv()), os.LookupEnv)
	logger.Info("server profile", slog.String("profile", string(p)), slog.String("source", src))
}

// seedMinimalEnv exports the minimal profile's env seeds so runtime settings
// pick them up as defaults; a real env var or a stored setting still wins.
func seedMinimalEnv(p profile.Profile, logger *slog.Logger) {
	if p != profile.Minimal {
		return
	}
	for k, v := range profile.For(p).EnvDefaults {
		if _, set := os.LookupEnv(k); set {
			continue
		}
		if err := os.Setenv(k, v); err != nil {
			logger.Warn("profile env seed failed", slog.String("key", k), slog.String("error", err.Error()))
		}
	}
}

func diskTotalBytes(dir string) int64 {
	info, err := diskfree.Stat(dir)
	if err != nil {
		return 0
	}
	return info.Total
}

// agentListenAddr binds the agent listener to loopback on minimal until a
// remote node exists; APP_AGENT_ADDR always wins.
func agentListenAddr(ctx context.Context, db *store.DB, localNodeID string) string {
	if os.Getenv("APP_AGENT_ADDR") != "" || !profile.For(profile.Active()).LoopbackAgent {
		return agentAddr()
	}
	nodes, err := db.ListNodes(ctx)
	if err != nil {
		return agentAddr()
	}
	for _, n := range nodes {
		if n.ID != localNodeID {
			return agentAddr()
		}
	}
	return loopbackAgentAddr
}

// startWhenWork runs start at once on a profile that does not defer it, and
// otherwise as soon as hasWork reports true, checking on a slow interval.
func startWhenWork(ctx context.Context, logger *slog.Logger, name string, hasWork func(context.Context) (bool, error), start func()) {
	if !profile.For(profile.Active()).LazyLoops {
		start()
		return
	}
	go func() {
		t := time.NewTimer(0)
		defer t.Stop()
		interval := profile.LazyStartInterval(os.LookupEnv)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			ok, err := hasWork(ctx)
			if err != nil {
				logger.Warn("deferred start check failed", slog.String("loop", name), slog.String("error", err.Error()))
			}
			if ok {
				logger.Info("starting deferred loop", slog.String("loop", name))
				start()
				return
			}
			t.Reset(interval)
		}
	}()
}

func hasScheduledBackups(db *store.DB) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		n, err := db.CountScheduledBackups(ctx)
		if err != nil || n > 0 {
			return n > 0, err
		}
		c, err := db.CountScheduledComposeServiceBackups(ctx)
		if err != nil || c > 0 {
			return c > 0, err
		}
		// Snapshots taken by hand still need their repository pruned and checked.
		repos, err := db.ListIncrementalRepositoryTargets(ctx)
		if err != nil || len(repos) > 0 {
			return len(repos) > 0, err
		}
		return volumesAwaitProtection(ctx, db)
	}
}

// startWhenConfigured runs start once the opt-in feature is configured. Waiting on a timer
// holds no goroutine, so an unused feature costs nothing and still applies without a restart.
func startWhenConfigured(ctx context.Context, every time.Duration, configured func(context.Context) bool, start func()) {
	startWhenConfiguredLive(ctx, func() time.Duration { return every }, configured, start)
}

// startWhenConfiguredLive reads the wait before each timer so a changed setting applies to the next wait.
func startWhenConfiguredLive(ctx context.Context, every func() time.Duration, configured func(context.Context) bool, start func()) {
	if ctx.Err() != nil {
		return
	}
	if configured(ctx) {
		start()
		return
	}
	time.AfterFunc(max(every(), time.Second), func() { startWhenConfiguredLive(ctx, every, configured, start) })
}

const lazyFailLogEvery = 20

// lazyWakeSettings is set at boot; until then the wake interval falls back to the built-in default.
var lazyWakeSettings atomic.Pointer[runtimesettings.Service]

func lazyLoopWake(ctx context.Context) time.Duration {
	return lazyWakeSettings.Load().LazyLoopWake(ctx)
}

// anyRows adapts a store list call into a has-work check.
func anyRows[T any](list func(context.Context) ([]T, error)) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		rows, err := list(ctx)
		return len(rows) > 0, err
	}
}

// startWhenUsed starts an idle-by-default loop once its trigger exists. The wait is a timer, not a
// goroutine, so an unused feature costs nothing and a new resource wakes the loop within one interval.
func startWhenUsed(ctx context.Context, logger *slog.Logger, name string, hasWork func(context.Context) (bool, error), start func()) {
	var fails atomic.Int64
	startWhenConfiguredLive(ctx, func() time.Duration { return lazyLoopWake(ctx) }, func(c context.Context) bool {
		ok, err := hasWork(c)
		if err != nil {
			// Logged on the first failure and every 20th after, so a broken check is visible but not noisy.
			if fails.Add(1)%lazyFailLogEvery == 1 {
				logger.Warn("deferred start check failed", slog.String("loop", name), slog.String("error", err.Error()))
			}
			return false
		}
		fails.Store(0)
		return ok
	}, start)
}

func settingOn(s *runtimesettings.Service, key string) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) { return s != nil && s.Bool(ctx, key), nil }
}

func settingPositive(s *runtimesettings.Service, key string) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) { return s != nil && s.Int(ctx, key) > 0, nil }
}

func settingNonEmpty(s *runtimesettings.Service, key string) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) { return strings.TrimSpace(s.String(ctx, key)) != "", nil }
}
