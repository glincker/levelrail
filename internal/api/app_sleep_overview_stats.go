package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type sleepStatsBatcher interface {
	GetSleepStatsBatch(ctx context.Context, names []string, now time.Time) (map[string]store.SleepStats, error)
}

// overviewSleepStats loads stats for names. Apps whose read fails are logged and left out.
func (rt *Router) overviewSleepStats(ctx context.Context, s sleepEventStore, names []string, now time.Time) map[string]store.SleepStats {
	if b, ok := s.(sleepStatsBatcher); ok {
		out, err := b.GetSleepStatsBatch(ctx, names, now)
		if err != nil {
			rt.logger.Warn("api: sleep overview: stats failed", slog.String("error", err.Error()))
		}
		return out
	}
	out := make(map[string]store.SleepStats, len(names))
	for _, name := range names {
		st, err := s.GetSleepStats(ctx, name, now)
		if err != nil {
			rt.logger.Warn("api: sleep overview: stats failed", slog.String("app", name), slog.String("error", err.Error()))
			continue
		}
		out[name] = st
	}
	return out
}
