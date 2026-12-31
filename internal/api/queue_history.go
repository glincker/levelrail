package api

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/queueview"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	metricQueueWaiting = "queue_waiting"
	metricQueueActive  = "queue_active"
	metricQueueFailed  = "queue_failed"
	metricQueueOldest  = "queue_oldest_waiting_seconds"
)

type sampleWriter interface {
	WriteSamples(ctx context.Context, samples []telemetry.Sample) error
}

// queueResourceID keys a queue's samples; it belongs to the database, not an app.
func queueResourceID(database, prefix, queue string) string {
	// ref: 0b0ad3deda9a
	return "queue:" + database + "/" + prefix + ":" + queue
}

// queueSeriesCap remembers which queues were recorded today. The app picks its
// queue names, so without a cap one app could push out everyone's history.
type queueSeriesCap struct {
	mu   sync.Mutex
	day  string
	seen map[string]map[string]struct{}
}

func (c *queueSeriesCap) admit(database string, queues []queueview.Queue, now time.Time) []queueview.Queue {
	maxID := envInt("APP_QUEUE_HISTORY_MAX_ID_BYTES", 200)
	maxSeries := envInt("APP_QUEUE_HISTORY_MAX_SERIES", 200)
	c.mu.Lock()
	defer c.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); c.day != day {
		c.day, c.seen = day, map[string]map[string]struct{}{}
	}
	seen := c.seen[database]
	if seen == nil {
		seen = map[string]struct{}{}
		c.seen[database] = seen
	}
	var out []queueview.Queue
	for _, q := range queues {
		if len(q.Prefix)+len(q.Name) > maxID {
			continue
		}
		id := queueResourceID(database, q.Prefix, q.Name)
		if _, ok := seen[id]; !ok {
			if len(seen) >= maxSeries {
				continue
			}
			seen[id] = struct{}{}
		}
		out = append(out, q)
	}
	return out
}

func queueSamples(database string, queues []queueview.Queue, at time.Time) []telemetry.Sample {
	var out []telemetry.Sample
	for _, q := range queues {
		id := queueResourceID(database, q.Prefix, q.Name)
		for metric, v := range map[string]*int64{metricQueueWaiting: q.Waiting, metricQueueActive: q.Active,
			metricQueueFailed: q.Failed, metricQueueOldest: q.OldestWaitingSeconds} {
			// An unknown number is a gap, never a zero.
			if v != nil {
				out = append(out, telemetry.Sample{ResourceID: id, Metric: metric, Timestamp: at, Value: float64(*v)})
			}
		}
	}
	return out
}

func (rt *Router) sampleQueueHistory(ctx context.Context, w sampleWriter, now time.Time) error {
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return err
	}
	linked := map[string]*store.DesiredDatabase{}
	for i := range apps {
		managed, _, err := rt.appQueueDatabases(ctx, &apps[i])
		if err != nil {
			return err
		}
		for name, d := range managed {
			linked[name] = d
		}
	}
	var loads []func() error
	for name, d := range linked {
		loads = append(loads, func() error {
			readCtx, cancel := context.WithTimeout(ctx, queueReadTimeout())
			defer cancel()
			cache := rt.queueCacheFor(name)
			if !cache.acquire(readCtx) {
				return nil
			}
			defer cache.release()
			src, _ := rt.queueSource(readCtx, d)
			if src == nil {
				return nil
			}
			reading, err := queueview.Read(readCtx, src, queueReadOptions(""))
			if err != nil {
				rt.logger.Warn("api: queue history: read failed", slog.String("database", name), slog.String("error", err.Error()))
				return nil
			}
			return w.WriteSamples(ctx, queueSamples(name, rt.queueSeries.admit(name, reading.Queues, now), now))
		})
	}
	return runBounded(envInt("APP_QUEUE_HISTORY_CONCURRENCY", 2), loads...)
}

// RunQueueHistorySampler records the depth and age of every linked queue.
func (rt *Router) RunQueueHistorySampler(ctx context.Context) {
	if rt.apps == nil || rt.databases == nil || rt.execRuntime == nil {
		return
	}
	w, ok := telemetrySink[sampleWriter](rt.telemetry)
	if !ok {
		rt.logger.Warn("api: queue history: no telemetry writer, history is not recorded")
		return
	}
	every := func(context.Context) time.Duration {
		return envDuration("APP_QUEUE_HISTORY_INTERVAL", time.Minute)
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		if err := rt.sampleQueueHistory(ctx, w, time.Now()); err != nil && !errors.Is(err, context.Canceled) {
			rt.logger.Warn("api: queue history: sample failed", slog.String("error", err.Error()))
		}
	})
}

type queueHistoryPoint struct {
	At                   time.Time `json:"at"`
	Waiting              *int64    `json:"waiting"`
	Active               *int64    `json:"active"`
	Failed               *int64    `json:"failed"`
	OldestWaitingSeconds *int64    `json:"oldest_waiting_seconds"`
}

type queueHistoryResource struct {
	Database      string              `json:"database"`
	Queue         string              `json:"queue"`
	Prefix        string              `json:"prefix"`
	From          time.Time           `json:"from"`
	To            time.Time           `json:"to"`
	BucketSeconds int                 `json:"bucket_seconds"`
	Points        []queueHistoryPoint `json:"points"`
}

// bucketQueueHistory lays samples on a fixed grid; a bucket holds the highest
// reading, and one without a reading stays null.
func bucketQueueHistory(series map[string][]telemetry.Sample, from, to time.Time, bucket time.Duration) []queueHistoryPoint {
	from = from.Truncate(bucket)
	n := int(to.Sub(from)/bucket) + 1
	out := make([]queueHistoryPoint, n)
	for i := range out {
		out[i].At = from.Add(time.Duration(i) * bucket).UTC()
	}
	for metric, samples := range series {
		for _, s := range samples {
			i := int(s.Timestamp.Sub(from) / bucket)
			if s.Timestamp.Before(from) || i >= n {
				continue
			}
			var slot **int64
			switch metric {
			case metricQueueWaiting:
				slot = &out[i].Waiting
			case metricQueueActive:
				slot = &out[i].Active
			case metricQueueFailed:
				slot = &out[i].Failed
			case metricQueueOldest:
				slot = &out[i].OldestWaitingSeconds
			default:
				continue
			}
			v := int64(math.Round(s.Value))
			if *slot == nil || v > **slot {
				*slot = &v
			}
		}
	}
	return out
}

// handleGetQueueHistory handles GET /api/v1/apps/{name}/queues/{database}/{queue}/history:
// depth and age of one queue over time.
func (rt *Router) handleGetQueueHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svc, ok := rt.loadQueueApp(w, r)
	if !ok {
		return
	}
	managed, _, err := rt.appQueueDatabases(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: queue history: load databases failed", err, slog.String("name", svc.Name))
		return
	}
	database := r.PathValue("database")
	if managed[database] == nil || !rt.stillAuthorized(ctx, r, AbilityRead, dbauthz.ResourcePrefix+database) {
		writeError(w, http.StatusNotFound, "no readable queue database of that name is linked to this app")
		return
	}
	window := 24 * time.Hour
	if raw := r.URL.Query().Get("window"); raw != "" {
		limit := envDuration("APP_QUEUE_HISTORY_MAX_WINDOW", 30*24*time.Hour)
		d, err := time.ParseDuration(raw)
		if err != nil || d < time.Minute || d > limit {
			writeError(w, http.StatusBadRequest, "window must be a duration from 1m to "+limit.String())
			return
		}
		window = d
	}
	prefix := r.URL.Query().Get("prefix")
	if prefix == "" {
		prefix = queuesDefaultPrefix
	}
	points := max(envInt("APP_QUEUE_HISTORY_POINTS", 288), 1)
	bucket := max((window / time.Duration(points)).Truncate(time.Minute), envDuration("APP_QUEUE_HISTORY_INTERVAL", time.Minute))
	to := time.Now().UTC()
	out := queueHistoryResource{Database: database, Queue: r.PathValue("queue"), Prefix: prefix, From: to.Add(-window), To: to,
		BucketSeconds: int(bucket / time.Second), Points: []queueHistoryPoint{}}
	// Samples are keyed by name: older ones belong to a deleted database of this name.
	if created, err := time.Parse(time.RFC3339, managed[database].CreatedAt); err == nil && created.After(out.From) {
		out.From = created.UTC()
		if out.From.After(to) {
			out.From = to
		}
	}
	if rt.telemetry == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	id := queueResourceID(database, prefix, out.Queue)
	series := map[string][]telemetry.Sample{}
	for _, metric := range []string{metricQueueWaiting, metricQueueActive, metricQueueFailed, metricQueueOldest} {
		samples, err := rt.telemetry.QueryMetrics(ctx, id, metric, out.From, to)
		if err != nil {
			rt.internalError(w, "api: queue history: read samples", err, slog.String("database", database))
			return
		}
		series[metric] = samples
	}
	if slices.ContainsFunc([]string{metricQueueWaiting, metricQueueActive, metricQueueFailed, metricQueueOldest},
		func(m string) bool { return len(series[m]) > 0 }) {
		out.Points = bucketQueueHistory(series, out.From, to, bucket)
	}
	writeJSON(w, http.StatusOK, out)
}
