package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/queueview"
	"github.com/glincker/levelrail/internal/store"
)

// How a database could be read. Only ok and partial carry numbers.
const (
	queuesStateOK          = "ok"
	queuesStatePartial     = "partial"
	queuesStateSuspended   = "suspended"
	queuesStateUnreachable = "unreachable"
	queuesStateUnreadable  = "unreadable"
	queuesStateNoAccess    = "no_access"
	queuesStateExternal    = "external"

	queuesDefaultPrefix = "bull"
)

type appQueuesResource struct {
	Databases []appQueuesDatabase `json:"databases"`
}

type appQueuesDatabase struct {
	Name          string            `json:"name"`
	Engine        string            `json:"engine,omitempty"`
	State         string            `json:"state"`
	ReadAt        string            `json:"read_at,omitempty"`
	NextCursor    string            `json:"next_cursor,omitempty"`
	DetailsHidden bool              `json:"details_hidden"`
	Queues        []queueview.Queue `json:"queues"`
}

type appQueueFailedResource struct {
	Database      string              `json:"database"`
	Queue         string              `json:"queue"`
	Prefix        string              `json:"prefix"`
	State         string              `json:"state"`
	DetailsHidden bool                `json:"details_hidden"`
	Jobs          []queueview.Failure `json:"jobs"`
}

// queueCache serializes the reads of one database and keeps the last first page, failed or not, briefly.
type queueCache struct {
	turn    chan struct{}
	at      time.Time
	reading queueview.Reading
	failed  bool
}

func newQueueCache() *queueCache { return &queueCache{turn: make(chan struct{}, 1)} }

// acquire waits for this database's turn and gives up with the request.
func (c *queueCache) acquire(ctx context.Context) bool {
	// ref: 040fa6d69c58
	select {
	case c.turn <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *queueCache) release() { <-c.turn }

func (rt *Router) queueCacheFor(database string) *queueCache {
	c, _ := rt.queueReads.LoadOrStore(database, newQueueCache())
	cache, ok := c.(*queueCache)
	if !ok {
		return newQueueCache()
	}
	return cache
}

func queueReadOptions(cursor string) queueview.Options {
	return queueview.Options{
		Cursor:    cursor,
		ScanCount: envInt("APP_QUEUES_SCAN_COUNT", 2000),
		ScanSteps: envInt("APP_QUEUES_SCAN_STEPS", 50),
		Budget:    time.Duration(envInt("APP_QUEUES_SCAN_BUDGET_SECONDS", 5)) * time.Second,
		MaxQueues: envInt("APP_QUEUES_MAX", 100),

		StalledAfter: time.Duration(envInt("APP_QUEUES_STALLED_SECONDS", 60)) * time.Second,
		Now:          time.Now,
	}
}

func isRedisFamilyEngine(engine string) bool {
	switch engine {
	case store.EngineRedis, store.EngineValkey, store.EngineKeyDB, store.EngineDragonfly:
		return true
	}
	return false
}

// appQueueDatabases lists the Redis family databases the app links, managed or external.
func (rt *Router) appQueueDatabases(ctx context.Context, svc *store.DesiredService) (map[string]*store.DesiredDatabase, []appQueuesDatabase, error) {
	var names []string
	for _, ref := range svc.DatabaseEnv {
		names = append(names, ref.Database)
	}
	if svc.DatabaseAttachment != nil {
		names = append(names, svc.DatabaseAttachment.DatabaseName)
	}
	slices.Sort(names)
	managed := map[string]*store.DesiredDatabase{}
	rows := []appQueuesDatabase{}
	for _, name := range slices.Compact(names) {
		row := appQueuesDatabase{Name: name, Queues: []queueview.Queue{}}
		d, err := rt.databases.GetDesiredDatabase(ctx, name)
		switch {
		case errors.Is(err, store.ErrDatabaseNotFound):
			if rt.externalDatabases == nil {
				continue
			}
			ext, err := rt.externalDatabases.GetExternalDatabase(ctx, name)
			if errors.Is(err, store.ErrExternalDatabaseNotFound) {
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			if !isRedisFamilyEngine(ext.Engine) {
				continue
			}
			row.Engine, row.State = ext.Engine, queuesStateExternal
		case err != nil:
			return nil, nil, err
		case !isRedisFamilyEngine(d.Engine):
			continue
		default:
			row.Engine = d.Engine
			managed[name] = d
		}
		rows = append(rows, row)
	}
	return managed, rows, nil
}

// queueSource reaches d's container. The state says why there is none.
func (rt *Router) queueSource(ctx context.Context, d *store.DesiredDatabase) (queueview.Source, string) {
	if d.Suspended {
		return nil, queuesStateSuspended
	}
	if rt.execRuntime == nil {
		return nil, queuesStateUnreachable
	}
	node, err := rt.execRuntime(d.NodeID)
	if err != nil {
		return nil, queuesStateUnreachable
	}
	inspectCtx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	state, err := node.InspectByName(inspectCtx, databaseContainerName(d.Name))
	if err != nil || state == nil || !state.Running {
		return nil, queuesStateUnreachable
	}
	return dbviewer.Target{Exec: node, ContainerID: state.ID, Limits: rt.databaseViewerLimits(ctx)}, queuesStateOK
}

// readQueues fills row with the queues of d, one read per database at a time.
func (rt *Router) readQueues(ctx context.Context, d *store.DesiredDatabase, cursor string, row *appQueuesDatabase) {
	cache := rt.queueCacheFor(d.Name)
	if !cache.acquire(ctx) {
		row.State = queuesStateUnreachable
		return
	}
	defer cache.release()
	src, state := rt.queueSource(ctx, d)
	if src == nil {
		row.State = state
		return
	}
	ttl := time.Duration(envInt("APP_QUEUES_CACHE_SECONDS", 5)) * time.Second
	reading, at, failed := cache.reading, cache.at, cache.failed
	if cursor != "" || time.Since(at) >= ttl {
		var err error
		reading, err = queueview.Read(ctx, src, queueReadOptions(cursor))
		at, failed = time.Now(), err != nil
		if failed {
			rt.logger.Warn("api: queue read failed", slog.String("database", d.Name), slog.String("error", err.Error()))
		}
		// A read cut off by the caller leaving says nothing about the database.
		if cursor == "" && ctx.Err() == nil {
			cache.reading, cache.at, cache.failed = reading, at, failed
		}
	}
	if failed {
		row.State = queuesStateUnreadable
		return
	}
	row.State, row.Queues, row.NextCursor = queuesStateOK, reading.Queues, reading.NextCursor
	if reading.Partial {
		row.State = queuesStatePartial
	}
	row.ReadAt = at.UTC().Format(time.RFC3339)
}

// handleAppQueues lists the job queues in an app's linked Redis family databases, with counts only.
func (rt *Router) handleAppQueues(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svc, ok := rt.loadQueueApp(w, r)
	if !ok {
		return
	}
	managed, rows, err := rt.appQueueDatabases(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: app queues: load databases failed", err, slog.String("name", svc.Name))
		return
	}
	only, cursor := r.URL.Query().Get("database"), r.URL.Query().Get("cursor")
	out := appQueuesResource{Databases: []appQueuesDatabase{}}
	for _, row := range rows {
		if only != "" && row.Name != only {
			continue
		}
		resource := dbauthz.ResourcePrefix + row.Name
		row.DetailsHidden = !rt.stillAuthorizedForDatabase(ctx, r, dbauthz.ActionRead, resource)
		switch d := managed[row.Name]; {
		case !rt.stillAuthorized(ctx, r, AbilityRead, resource):
			row.State, row.DetailsHidden = queuesStateNoAccess, true
		case d != nil:
			at := ""
			if only != "" {
				at = cursor
			}
			rt.readQueues(ctx, d, at, &row)
		}
		out.Databases = append(out.Databases, row)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) loadQueueApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, bool) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: app queues: load app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

// handleAppQueueFailed lists recent failed jobs of one queue.
func (rt *Router) handleAppQueueFailed(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svc, ok := rt.loadQueueApp(w, r)
	if !ok {
		return
	}
	managed, _, err := rt.appQueueDatabases(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: queue failures: load databases failed", err, slog.String("name", svc.Name))
		return
	}
	database := r.PathValue("database")
	d := managed[database]
	resource := dbauthz.ResourcePrefix + database
	if d == nil || !rt.stillAuthorized(ctx, r, AbilityRead, resource) {
		writeError(w, http.StatusNotFound, "no readable queue database of that name is linked to this app")
		return
	}
	prefix := r.URL.Query().Get("prefix")
	if prefix == "" {
		prefix = queuesDefaultPrefix
	}
	out := appQueueFailedResource{
		Database: database, Queue: r.PathValue("queue"), Prefix: prefix, State: queuesStateOK,
		DetailsHidden: !rt.stillAuthorizedForDatabase(ctx, r, dbauthz.ActionRead, resource),
		Jobs:          []queueview.Failure{},
	}
	if out.DetailsHidden {
		writeJSON(w, http.StatusOK, out)
		return
	}
	cache := rt.queueCacheFor(d.Name)
	if !cache.acquire(ctx) {
		out.State = queuesStateUnreachable
		writeJSON(w, http.StatusOK, out)
		return
	}
	defer cache.release()
	src, state := rt.queueSource(ctx, d)
	if src == nil {
		out.State = state
		writeJSON(w, http.StatusOK, out)
		return
	}
	jobs, err := queueview.Failures(ctx, src, prefix, out.Queue, envInt("APP_QUEUES_FAILED_LIMIT", 20), envInt("APP_QUEUES_REASON_BYTES", 500))
	if err != nil {
		rt.logger.Warn("api: queue failures read failed", slog.String("database", d.Name), slog.String("error", err.Error()))
		out.State = queuesStateUnreadable
	} else {
		out.Jobs = jobs
	}
	writeJSON(w, http.StatusOK, out)
}
