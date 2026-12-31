package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/dbstats"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// redisMemoryAttentionItems names each visible database near its maxmemory limit.
// A database with no limit (maxmemory 0) or no recent sample is silent.
func (rt *Router) redisMemoryAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 6c827ffb6849
	if rt.telemetry == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	warn := rt.runtimeSettings.Int(ctx, runtimesettings.KeyRedisMemoryWarnPercent)
	if warn <= 0 {
		return nil
	}
	limits, err := rt.telemetry.LatestByMetric(ctx, telemetry.MetricDBMemoryMax)
	if err != nil {
		rt.logger.Warn("api: attention feed: database memory limits failed", slog.String("error", err.Error()))
		return nil
	}
	used, err := rt.telemetry.LatestByMetric(ctx, telemetry.MetricDBMemoryUsed)
	if err != nil {
		rt.logger.Warn("api: attention feed: database memory use failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database memory visibility failed", slog.String("error", err.Error()))
		return nil
	}
	cutoff := now.Add(-time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyRedisMemoryStaleSeconds)) * time.Second)
	byID := make(map[string]telemetry.Sample, len(used))
	for _, s := range used {
		byID[s.ResourceID] = s
	}
	prefix := dbstats.ResourceID("")
	var items []attention.Item
	for _, limit := range limits {
		name, ok := strings.CutPrefix(limit.ResourceID, prefix)
		u, found := byID[limit.ResourceID]
		if !ok || !found || limit.Value <= 0 || u.Timestamp.Before(cutoff) || limit.Timestamp.Before(cutoff) || !canSee(name) {
			continue
		}
		pct := u.Value / limit.Value * 100
		if pct < float64(warn) {
			continue
		}
		detail := fmt.Sprintf("Using %.0f%% of maxmemory (warning at %d%%). At the limit, writes fail or keys are evicted.", pct, warn)
		items = append(items, feedItem(attention.Warning, attention.KindRedisMemory, name, detail, map[string]string{"database": name}))
	}
	return items
}
