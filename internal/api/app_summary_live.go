package api

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAppsSummaryCacheSeconds = "APP_APPS_SUMMARY_CACHE_SECONDS"
	envAppsSummaryCacheMax     = "APP_APPS_SUMMARY_CACHE_MAX_ENTRIES"
	envAppsSummaryTimeout      = "APP_APPS_SUMMARY_TIMEOUT"

	defaultAppsSummaryCacheSeconds = 30
	defaultAppsSummaryCacheMax     = 500
	defaultAppsSummaryTimeout      = 800 * time.Millisecond
	// summaryFetchWorkers bounds node round trips one list request starts.
	summaryFetchWorkers = 8
)

// liveSignals are the optional values read from a node for one app. A nil field means unknown.
type liveSignals struct {
	restarts   *int
	increasing bool
	dbSize     *int64
	at         time.Time
}

// summaryCache is a bounded name to signals map; an expired entry stays until evicted so a rising restart count can be seen.
type summaryCache struct {
	mu sync.Mutex
	m  map[string]liveSignals
	// tried holds the last refresh start per key, so a failing node is not asked on every request.
	tried map[string]time.Time
	busy  map[string]bool
	sem   chan struct{}
	wg    sync.WaitGroup
}

// summaryStaleFactor is how many TTLs an old value may still be shown while it refreshes.
const summaryStaleFactor = 4

// summaryColdWaitDivisor sets the wait for never read apps as a share of the fetch timeout; the full
// timeout keeps restarts from vanishing on the first list after a server restart.
const summaryColdWaitDivisor = 1

// lookup returns a still showable value and claims the refresh when it is due and nobody else holds it.
func (c *summaryCache) lookup(key string, now time.Time, ttl time.Duration, maxEntries int) (sig liveSignals, show, claimed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.m[key]
	show = ok && now.Sub(s.at) < ttl*summaryStaleFactor
	if (ok && now.Sub(s.at) < ttl) || c.busy[key] {
		return s, show, false
	}
	if at, tried := c.tried[key]; tried && !ok && now.Sub(at) < ttl {
		return s, show, false
	}
	if c.busy == nil {
		c.busy, c.tried = map[string]bool{}, map[string]time.Time{}
		c.sem = make(chan struct{}, summaryFetchWorkers)
	}
	if len(c.tried) >= maxEntries {
		clear(c.tried)
	}
	c.busy[key], c.tried[key] = true, now
	return s, show, true
}

func (c *summaryCache) release(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.busy, key)
}

// wait blocks until every background refresh has finished.
func (c *summaryCache) wait() { c.wg.Wait() }

func (c *summaryCache) fresh(name string, now time.Time, ttl time.Duration) (liveSignals, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.m[name]
	return s, ok && now.Sub(s.at) < ttl
}

func (c *summaryCache) put(name string, s liveSignals, now time.Time, maxEntries int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[string]liveSignals)
	}
	prev, had := c.m[name]
	if s.restarts != nil && had && prev.restarts != nil {
		switch {
		case *s.restarts > *prev.restarts:
			s.increasing = true
		case *s.restarts == *prev.restarts:
			s.increasing = prev.increasing
		}
	}
	s.at = now
	if !had {
		for len(c.m) >= maxEntries && len(c.m) > 0 {
			oldest, oldestAt := "", now
			for k, v := range c.m {
				if oldest == "" || v.at.Before(oldestAt) {
					oldest, oldestAt = k, v.at
				}
			}
			delete(c.m, oldest)
		}
	}
	c.m[name] = s
}

// summaryCacheKey keeps entries holding a database size apart from those without one.
func summaryCacheKey(name string, withDBSize bool) string {
	if withDBSize {
		return name + "\x00db"
	}
	return name
}

// summaryCacheTTL is the live setting; 0 or less disables live signals.
func (rt *Router) summaryCacheTTL(ctx context.Context) time.Duration {
	n := defaultAppsSummaryCacheSeconds
	if rt.runtimeSettings != nil {
		n = rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppsSummaryCacheSeconds)
	} else {
		n = envIntDefault(envAppsSummaryCacheSeconds, n)
	}
	return time.Duration(n) * time.Second
}

// liveSummarySignals returns cached restarts and database size for the page of apps and refreshes
// due ones in the background; only never read apps are waited for, and only briefly.
// withDBSize is true only for callers allowed to see database sizes; the exec never runs otherwise.
func (rt *Router) liveSummarySignals(ctx context.Context, svcs []store.DesiredService, kinds map[string]string, now time.Time, withDBSize bool) map[string]liveSignals {
	ttl := rt.summaryCacheTTL(ctx)
	if ttl <= 0 {
		return nil
	}
	maxEntries := rt.tunableInt(ctx, runtimesettings.KeyAppsSummaryCacheMaxEntries, envAppsSummaryCacheMax, defaultAppsSummaryCacheMax)
	timeout := rt.tunableDuration(ctx, runtimesettings.KeyAppsSummaryTimeout, envAppsSummaryTimeout, defaultAppsSummaryTimeout)

	c := &rt.appSummaryCache
	out := make(map[string]liveSignals, len(svcs))
	// Pointers, not copies: a cold cache claims every app and the wide struct copies dominated list allocations.
	var due, cold []*store.DesiredService
	for i := range svcs {
		name := svcs[i].Name
		if kinds[name] == appKindCron {
			continue
		}
		sig, show, claimed := c.lookup(summaryCacheKey(name, withDBSize), now, ttl, maxEntries)
		if show {
			out[name] = sig
		}
		if claimed {
			due = append(due, &svcs[i])
			if !show {
				cold = append(cold, &svcs[i])
			}
		}
	}
	if len(due) == 0 {
		return out
	}

	done := rt.refreshLiveSignals(context.WithoutCancel(ctx), due, kinds, withDBSize, timeout, maxEntries)
	if len(cold) == 0 {
		return out
	}
	select {
	case <-done:
	case <-time.After(timeout / summaryColdWaitDivisor):
	case <-ctx.Done():
	}
	for _, s := range cold {
		if sig, ok := c.fresh(summaryCacheKey(s.Name, withDBSize), time.Now(), ttl); ok {
			out[s.Name] = sig
		}
	}
	return out
}

// refreshLiveSignals reads the claimed apps off the request path, each within timeout, and closes the channel when done.
func (rt *Router) refreshLiveSignals(ctx context.Context, due []*store.DesiredService, kinds map[string]string, withDBSize bool, timeout time.Duration, maxEntries int) <-chan struct{} {
	c := &rt.appSummaryCache
	// kinds is copied: the caller's map must not be read after the request returns.
	own := make(map[string]string, len(due))
	for _, s := range due {
		own[s.Name] = kinds[s.Name]
	}
	done := make(chan struct{})
	var batch sync.WaitGroup
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer close(done)
		instanceID := rt.summaryInstanceID(ctx)
		for _, s := range due {
			key := summaryCacheKey(s.Name, withDBSize)
			c.sem <- struct{}{}
			batch.Add(1)
			go func() {
				defer batch.Done()
				defer func() { <-c.sem; c.release(key) }()
				fctx, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				if sig, ok := rt.fetchLiveSignals(fctx, *s, own[s.Name], instanceID, withDBSize); ok {
					c.put(key, sig, time.Now(), maxEntries)
				}
			}()
		}
		batch.Wait()
	}()
	return done
}

func (rt *Router) summaryInstanceID(ctx context.Context) string {
	src, ok := rt.appGroups.(interface {
		GetOrCreateInstanceID(ctx context.Context) (string, error)
	})
	if !ok {
		return ""
	}
	id, err := src.GetOrCreateInstanceID(ctx)
	if err != nil {
		return ""
	}
	return id
}

func (rt *Router) fetchLiveSignals(ctx context.Context, svc store.DesiredService, kind, instanceID string, withDBSize bool) (liveSignals, bool) {
	var sig liveSignals
	if n, ok := rt.liveRestarts(ctx, svc, instanceID); ok {
		sig.restarts = &n
	}
	if withDBSize && kind == appKindDatabase {
		if size, ok := rt.liveDBSize(ctx, svc.Name); ok {
			sig.dbSize = &size
		}
	}
	return sig, sig.restarts != nil || sig.dbSize != nil
}

// liveRestarts sums Docker's RestartCount over the app's replicas through the node's inspector.
func (rt *Router) liveRestarts(ctx context.Context, svc store.DesiredService, instanceID string) (int, bool) {
	lister, err := rt.exposureLister(svc.NodeID)
	if err != nil || lister == nil || instanceID == "" {
		return 0, false
	}
	inspector, ok := lister.(docker.ContainerDetailInspector)
	if !ok {
		return 0, false
	}
	list, err := inspector.InspectContainerDetails(ctx, docker.DetailQuery{
		NamePrefix: svc.Name + "-", LabelKey: spec.InstanceLabelKey, LabelValue: instanceID, Limit: max(svc.Replicas, 1) * 2,
		SkipImageDigests: true,
	})
	if err != nil {
		return 0, false
	}
	total, seen := 0, false
	for _, d := range list {
		if d.InstanceID == instanceID && application.OwnsContainer(svc.Name, d.Name) {
			total += d.RestartCount
			seen = true
		}
	}
	return total, seen
}

// liveDBSize reuses the database viewer's catalog read, so only SQL databases Levelrail runs report a size.
func (rt *Router) liveDBSize(ctx context.Context, name string) (int64, bool) {
	if rt.databases == nil || rt.execRuntime == nil {
		return 0, false
	}
	desired, err := rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil || desired == nil {
		if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
			rt.logger.Debug("api: apps summary: load database failed", "name", name)
		}
		return 0, false
	}
	var dialect dbviewer.Dialect
	switch desired.Engine {
	case store.EnginePostgres:
		dialect = dbviewer.DialectPostgres
	case store.EngineMySQL:
		dialect = dbviewer.DialectMySQL
	case store.EngineMariaDB:
		dialect = dbviewer.DialectMariaDB
	default:
		return 0, false
	}
	nodeRuntime, err := rt.execRuntime(desired.NodeID)
	if err != nil {
		return 0, false
	}
	state, err := nodeRuntime.InspectByName(ctx, databaseContainerName(name))
	if err != nil || state == nil || !state.Running {
		return 0, false
	}
	ev, err := dbviewer.Target{
		Exec: nodeRuntime, ContainerID: state.ID, Dialect: dialect, Limits: rt.databaseViewerLimits(ctx),
	}.Evidence(ctx)
	if err != nil {
		return 0, false
	}
	return ev.DatabaseSizeBytes, true
}

// applyLiveSignals copies the known live values onto the summary.
func applyLiveSignals(s *appListSummary, sig liveSignals) {
	if s == nil {
		return
	}
	s.Restarts = sig.restarts
	s.RestartsIncreasing = sig.increasing && sig.restarts != nil
	s.DBSizeBytes = sig.dbSize
}
