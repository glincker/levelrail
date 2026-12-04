package alerting

import (
	"fmt"
	"strings"
)

// Rule kinds on the sampled Postgres figures.
const (
	KindDatabaseCacheHitLow Kind = "database_cache_hit_low"
	KindDatabaseLongQueries Kind = "database_long_queries"
)

// cacheClearPoints keeps a firing cache rule firing until the ratio is clearly back above the line.
const cacheClearPoints = 2.0

func cacheHitBreach(d DatabaseAlertInput, p DatabaseAlertPolicy, wasFiring bool) (DatabaseBreach, bool) {
	blocks := d.CacheHits + d.CacheReads
	if !p.CacheHitEnabled || p.CacheHitPercent <= 0 || blocks <= 0 || blocks < p.CacheHitMinBlocks {
		return DatabaseBreach{}, false
	}
	pct := d.CacheHits / blocks * 100
	line := p.CacheHitPercent
	if wasFiring {
		line += cacheClearPoints
	}
	if pct >= line {
		return DatabaseBreach{}, false
	}
	return DatabaseBreach{Database: d.Name, Value: pct, Notice: fmt.Sprintf(
		"%s served %.1f%% of block reads from cache (alert below %.0f%%). What to do: give the database more memory, or look for queries scanning large tables. %s",
		d.Name, pct, p.CacheHitPercent, databasePath(d.Name, "metrics"))}, true
}

func longQueriesBreach(d DatabaseAlertInput, p DatabaseAlertPolicy) (DatabaseBreach, bool) {
	if !p.LongQueriesEnabled || p.LongQueriesCount <= 0 || !d.LongQueriesKnown || d.LongQueries < p.LongQueriesCount {
		return DatabaseBreach{}, false
	}
	return DatabaseBreach{Database: d.Name, Value: d.LongQueries, Notice: fmt.Sprintf(
		"%s has %.0f long running queries (alert at %.0f). What to do: open the active queries view and cancel or tune them. %s",
		d.Name, d.LongQueries, p.LongQueriesCount, databasePath(d.Name, "metrics"))}, true
}

// unmeasuredDatabases lists databases whose missing figures must not resolve a firing rule of this kind.
func unmeasuredDatabases(kind Kind, in []DatabaseAlertInput, p DatabaseAlertPolicy) []string {
	enabled := map[Kind]bool{
		KindDatabaseConnectionsSaturated: p.ConnectionsEnabled,
		KindDatabaseCacheHitLow:          p.CacheHitEnabled,
		KindDatabaseLongQueries:          p.LongQueriesEnabled,
	}
	if !enabled[kind] {
		return nil
	}
	var names []string
	for _, d := range in {
		if d.Unmeasured {
			names = append(names, d.Name)
		}
	}
	return names
}

func unmeasuredNotice(names []string) string {
	return "No fresh statistics from " + strings.Join(names, ", ") + ", so the alert stays open."
}
