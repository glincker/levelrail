package napmem

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// The slept event is written after the stop is asked, so a quick reclaim can precede it.
const (
	recordAttempts = 5
	recordRetry    = time.Second
)

// One reclaim at a time, so many naps together do not flood the swap device.
var gate sync.Mutex

// The latest nap per app: a queued reclaim of an older one must not run.
var latest sync.Map

// Reclaimer releases napping apps' memory in the background.
type Reclaimer struct {
	Host    Host
	Enabled func(context.Context) bool
	// ChunkBytes bounds each reclaim write; nil or 0 uses DefaultChunkBytes.
	ChunkBytes func(context.Context) int64
	// Record stores the measured freed bytes on the sleep that began by napAt,
	// false when there is no sleep to attach them to yet.
	Record func(ctx context.Context, app string, napAt time.Time, freed int64) (bool, error)
	Logger *slog.Logger
}

// Release starts a reclaim of app's paused containers and returns at once.
func (r *Reclaimer) Release(ctx context.Context, app string, containerIDs []string) {
	// ref: af7a49938ab7
	if r.Enabled != nil && !r.Enabled(ctx) {
		return
	}
	napAt := time.Now()
	latest.Store(app, napAt)
	// The reconcile pass ends long before a large reclaim does.
	go r.run(context.WithoutCancel(ctx), app, napAt, containerIDs)
}

func (r *Reclaimer) run(ctx context.Context, app string, napAt time.Time, ids []string) {
	live := func() bool {
		cur, ok := latest.Load(app)
		return ok && cur == any(napAt) && (r.Enabled == nil || r.Enabled(ctx))
	}
	var chunk int64
	if r.ChunkBytes != nil {
		chunk = r.ChunkBytes(ctx)
	}
	gate.Lock()
	freed, ok := Release(r.Host, ids, chunk, live)
	gate.Unlock()
	if !ok || r.Record == nil {
		return
	}
	logger := r.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("napmem: released napping app memory", slog.String("app", app), slog.Int64("bytes", freed))
	for attempt := range recordAttempts {
		if attempt > 0 {
			time.Sleep(recordRetry)
		}
		done, err := r.Record(ctx, app, napAt, freed)
		if err != nil {
			logger.Warn("napmem: record freed memory failed", slog.String("app", app), slog.String("error", err.Error()))
			return
		}
		if done {
			return
		}
	}
}
