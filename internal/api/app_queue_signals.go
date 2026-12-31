package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/autoscale"
	"github.com/glincker/levelrail/internal/queueview"
	"github.com/glincker/levelrail/internal/store"
)

// queueReadTimeout bounds one engine or autoscaler read, waiting for the database's turn included.
func queueReadTimeout() time.Duration {
	// ref: bd8454c82505
	return time.Duration(envInt("APP_QUEUES_READ_TIMEOUT_SECONDS", envInt("APP_QUEUES_SCAN_BUDGET_SECONDS", 5))) * time.Second
}

// withQueue runs read on the named queue of a database the app still links. Its error says why in words.
// It has its own deadline, so one stuck database cannot hold up other rules or apps.
func (rt *Router) withQueue(ctx context.Context, app string, ref queueview.Ref, read func(context.Context, queueview.Source) error) error {
	ctx, cancel := context.WithTimeout(ctx, queueReadTimeout())
	defer cancel()
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	managed, _, err := rt.appQueueDatabases(ctx, svc)
	if err != nil {
		return fmt.Errorf("load linked databases: %w", err)
	}
	d := managed[ref.Database]
	if d == nil {
		return fmt.Errorf("the app does not link a managed Redis database named %s", ref.Database)
	}
	cache := rt.queueCacheFor(d.Name)
	if !cache.acquire(ctx) {
		return fmt.Errorf("reading database %s timed out", d.Name)
	}
	defer cache.release()
	src, state := rt.queueSource(ctx, d)
	if src == nil {
		return fmt.Errorf("database %s is %s", d.Name, state)
	}
	if err := read(ctx, src); errors.Is(err, queueview.ErrNoQueue) {
		return fmt.Errorf("database %s has no queue %s with prefix %s", d.Name, ref.Queue, ref.Prefix)
	} else if err != nil {
		rt.logger.Warn("api: queue read failed", slog.String("database", d.Name), slog.String("error", err.Error()))
		return fmt.Errorf("the queues of database %s could not be read", d.Name)
	}
	return nil
}

// QueueWaiting is the number of jobs waiting in one queue, for the backlog alert.
func (rt *Router) QueueWaiting(ctx context.Context, app string, ref queueview.Ref) (int64, error) {
	var out int64
	err := rt.withQueue(ctx, app, ref, func(ctx context.Context, src queueview.Source) error {
		q, err := queueview.Depth(ctx, src, ref.Prefix, ref.Queue, time.Now())
		if err != nil {
			return err
		}
		if q.Waiting == nil {
			return errors.New("waiting count unknown")
		}
		out = *q.Waiting
		return nil
	})
	return out, err
}

// QueueFailedSince is the number of jobs that failed since a time, at most limit.
func (rt *Router) QueueFailedSince(ctx context.Context, app string, ref queueview.Ref, since time.Time, limit int) (int64, error) {
	var out int64
	err := rt.withQueue(ctx, app, ref, func(ctx context.Context, src queueview.Source) error {
		n, err := queueview.FailedSince(ctx, src, ref.Prefix, ref.Queue, since, limit)
		out = n
		return err
	})
	return out, err
}

// queue reads waiting plus active jobs per replica. A paused or unreadable queue is unknown, so replicas hold.
func (g autoscaleSignals) queue(ctx context.Context, p autoscale.Policy, current int) autoscale.Reading {
	ref, ok := queueview.ParseRef(p.Metric)
	if !ok {
		return autoscale.Reading{Note: "the queue reference is not valid"}
	}
	var q queueview.Queue
	err := g.rt.withQueue(ctx, p.App, ref, func(ctx context.Context, src queueview.Source) error {
		var err error
		q, err = queueview.Depth(ctx, src, ref.Prefix, ref.Queue, time.Now())
		return err
	})
	switch {
	case err != nil:
		return autoscale.Reading{Note: err.Error()}
	case q.Paused == nil || q.Waiting == nil || q.Active == nil:
		return autoscale.Reading{Note: "the queue counts are unknown"}
	case *q.Paused:
		return autoscale.Reading{Note: "the queue is paused"}
	}
	return autoscale.Reading{Value: float64(*q.Waiting+*q.Active) / float64(max(current, 1)), Known: true}
}

// checkQueueRef refuses a queue of a database the app does not link or the caller cannot read.
func (rt *Router) checkQueueRef(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, metric string) bool {
	ref, ok := queueview.ParseRef(metric)
	if !ok {
		writeError(w, http.StatusBadRequest, "a queue metric must look like queue:<database>/<queue>")
		return false
	}
	unknown := "the app does not link a readable managed Redis database named " + ref.Database
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, unknown), databaseRef(ref.Database)) {
		return false
	}
	managed, _, err := rt.appQueueDatabases(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: queue reference: load databases failed", err, slog.String("name", svc.Name))
		return false
	}
	if managed[ref.Database] == nil {
		writeError(w, http.StatusBadRequest, unknown)
		return false
	}
	return true
}
