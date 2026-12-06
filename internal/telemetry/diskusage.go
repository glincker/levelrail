package telemetry

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"
)

// Data sources of the telemetry database as the disk budget reports them.
const (
	SourceMetrics    = "metrics"
	SourceLogs       = "logs"
	SourceTraces     = "traces"
	SourceErrors     = "errors"
	SourceRequests   = "requests"
	SourceDeployLogs = "deploy_logs"
	SourceOther      = "other"
)

var usageSources = []string{SourceMetrics, SourceLogs, SourceTraces, SourceErrors, SourceRequests, SourceDeployLogs, SourceOther}

// budgetTable is one table the budget measures, and may trim when cuttable.
type budgetTable struct {
	source, table string
	// key orders the oldest rows first and bounds a delete batch.
	key, tsCol string
	nanos      bool
	filter     string
}

// budgetTables lists the trimmable tables of each source in the order they are trimmed.
var budgetTables = []budgetTable{
	{source: SourceTraces, table: "spans", key: "start_ns", tsCol: "start_ns", nanos: true},
	{source: SourceRequests, table: "request_samples", key: "id", tsCol: "ts"},
	{source: SourceRequests, table: "request_audience", key: "ts", tsCol: "ts"},
	{source: SourceRequests, table: "request_upstreams", key: "ts", tsCol: "ts"},
	{source: SourceRequests, table: "request_breakdown", key: "ts", tsCol: "ts"},
	{source: SourceLogs, table: "log_entries", key: "id", tsCol: "ts", nanos: true},
	{source: SourceMetrics, table: "metric_samples", key: "ts", tsCol: "ts"},
	{source: SourceMetrics, table: "metric_rollups", key: "ts", tsCol: "ts", filter: "tier = 60"},
	{source: SourceMetrics, table: "metric_rollups", key: "ts", tsCol: "ts", filter: "tier = 3600"},
	{source: SourceErrors, table: "error_events", key: "ts_ns", tsCol: "ts_ns", nanos: true},
}

// sourceOfTable maps a table name (including FTS shadow tables) to its source.
func sourceOfTable(table string) string {
	// ref: 79e81371aa4b
	switch {
	case table == "metric_samples" || table == "metric_rollups":
		return SourceMetrics
	case strings.HasPrefix(table, "log_entries"):
		return SourceLogs
	case table == "spans":
		return SourceTraces
	case table == "error_events" || table == "error_issues":
		return SourceErrors
	case strings.HasPrefix(table, "request_"):
		return SourceRequests
	case table == "deploy_logs":
		return SourceDeployLogs
	}
	return SourceOther
}

// SourceUsage is the stored volume of one source.
type SourceUsage struct {
	Source string
	Bytes  int64
	Rows   int64
	// Cuttable counts the rows the budget may delete; metric rows not yet rolled up are never among them.
	Cuttable int64
}

// DiskUsage is the telemetry database split by source.
type DiskUsage struct {
	Sources []SourceUsage
	// LiveBytes is the used pages, the figure the budget is compared with.
	LiveBytes, FileBytes, FreeBytes int64
	// Shrinks is true when freed pages can be returned to the filesystem without a full rewrite.
	Shrinks bool
	// Estimated is true when dbstat is missing and the split is derived from row counts.
	Estimated bool
}

// Source returns the usage of one source, zero when unknown.
func (u DiskUsage) Source(name string) SourceUsage {
	for _, s := range u.Sources {
		if s.Source == name {
			return s
		}
	}
	return SourceUsage{Source: name}
}

type pageStats struct {
	pages, free, size, mode int64
}

func (p pageStats) live() int64 { return (p.pages - p.free) * p.size }

func (db *DB) pageStats(ctx context.Context) (pageStats, error) {
	var p pageStats
	for _, q := range []struct {
		pragma string
		dst    *int64
	}{{"page_count", &p.pages}, {"freelist_count", &p.free}, {"page_size", &p.size}, {"auto_vacuum", &p.mode}} {
		if err := db.QueryRowContext(ctx, "PRAGMA "+q.pragma).Scan(q.dst); err != nil {
			return p, fmt.Errorf("telemetry: %s: %w", q.pragma, err)
		}
	}
	return p, nil
}

// LiveBytes returns the used pages of the database, cheap enough for every sweep.
func (db *DB) LiveBytes(ctx context.Context) (int64, error) {
	p, err := db.pageStats(ctx)
	if err != nil {
		return 0, err
	}
	return p.live(), nil
}

// HasRows reports whether any telemetry is stored.
func (db *DB) HasRows(ctx context.Context) (bool, error) {
	tables := []string{"error_issues", "deploy_logs"}
	for _, t := range budgetTables {
		tables = append(tables, t.table)
	}
	for _, table := range tables {
		var has bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+`)`).Scan(&has); err != nil {
			return false, fmt.Errorf("telemetry: rows in %s: %w", table, err)
		}
		if has {
			return true, nil
		}
	}
	return false, nil
}

// DiskUsage measures bytes and rows per source. It scans the database, so callers cache or run it rarely.
func (db *DB) DiskUsage(ctx context.Context) (DiskUsage, error) {
	p, err := db.pageStats(ctx)
	if err != nil {
		return DiskUsage{}, err
	}
	out := DiskUsage{LiveBytes: p.live(), FileBytes: p.pages * p.size, FreeBytes: p.free * p.size, Shrinks: p.mode == 2}
	by := map[string]*SourceUsage{}
	for _, name := range usageSources {
		by[name] = &SourceUsage{Source: name}
	}
	limits, err := db.cutLimits(ctx)
	if err != nil {
		return DiskUsage{}, err
	}
	for _, t := range budgetTables {
		total, err := db.countRows(ctx, t, math.MaxInt64)
		if err != nil {
			return DiskUsage{}, err
		}
		cuttable := total
		if limit := limits.of(t); limit != math.MaxInt64 {
			if cuttable, err = db.countRows(ctx, t, limit); err != nil {
				return DiskUsage{}, err
			}
		}
		by[t.source].Rows += total
		by[t.source].Cuttable += cuttable
	}
	for table, source := range map[string]string{"error_issues": SourceErrors, "deploy_logs": SourceDeployLogs} {
		var n int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			return DiskUsage{}, fmt.Errorf("telemetry: count %s: %w", table, err)
		}
		by[source].Rows += n
	}
	byTable, ok := db.dbstatBytes(ctx)
	if ok {
		var counted int64
		for table, n := range byTable {
			by[sourceOfTable(table)].Bytes += n
			counted += n
		}
		by[SourceOther].Bytes += max(out.LiveBytes-counted, 0)
	} else {
		out.Estimated = true
		estimateBytes(by, out.LiveBytes)
	}
	for _, name := range usageSources {
		out.Sources = append(out.Sources, *by[name])
	}
	return out, nil
}

// dbstatBytes returns bytes per table with its indexes; false when dbstat is not compiled in.
func (db *DB) dbstatBytes(ctx context.Context) (map[string]int64, bool) {
	rows, err := db.QueryContext(ctx, `SELECT m.tbl_name, SUM(s.pgsize) FROM dbstat s
		JOIN sqlite_master m ON m.name = s.name GROUP BY m.tbl_name`)
	if err != nil {
		return nil, false
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var table string
		var n int64
		if err := rows.Scan(&table, &n); err != nil {
			return nil, false
		}
		out[table] = n
	}
	if rows.Err() != nil || len(out) == 0 {
		return nil, false
	}
	return out, true
}

// estRowWeight is the relative size of a row of each source, used only without dbstat.
var estRowWeight = map[string]int64{
	SourceMetrics: estRollupRowBytes, SourceLogs: 400, SourceTraces: 500, SourceErrors: 1500,
	SourceRequests: 150, SourceDeployLogs: 200,
}

// estimateBytes shares the live bytes out by weighted row count.
func estimateBytes(by map[string]*SourceUsage, live int64) {
	var total int64
	for name, u := range by {
		total += u.Rows * estRowWeight[name]
	}
	if total == 0 {
		by[SourceOther].Bytes = live
		return
	}
	var used int64
	for name, u := range by {
		u.Bytes = int64(float64(live) * float64(u.Rows*estRowWeight[name]) / float64(total))
		used += u.Bytes
	}
	by[SourceOther].Bytes += max(live-used, 0)
}

// cutLimits holds the exclusive upper timestamp (seconds) of the rows each metric tier may lose.
type cutLimits struct{ raw, minute, hour int64 }

func (l cutLimits) of(t budgetTable) int64 {
	switch {
	case t.table == "metric_samples":
		return l.raw
	case t.filter == "tier = 60":
		return l.minute
	case t.filter == "tier = 3600":
		return l.hour
	}
	return math.MaxInt64
}

// cutLimits mirrors pruneOldestTenth: only rows the next tier already covers, and the newest hour stays.
func (db *DB) cutLimits(ctx context.Context) (cutLimits, error) {
	var l cutLimits
	raw, err := db.rollupWatermark(ctx, tierMinute)
	if err != nil {
		return l, err
	}
	if l.minute, err = db.rollupWatermark(ctx, tierHour); err != nil {
		return l, err
	}
	l.raw = max(raw-cumulativeLookbackSeconds(), 0)
	var newest sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(ts) FROM metric_rollups WHERE tier = 3600`).Scan(&newest); err != nil {
		return l, fmt.Errorf("telemetry: newest hour rollup: %w", err)
	}
	l.hour = newest.Int64
	return l, nil
}

// where builds the shared predicate: the table filter and rows older than limit.
func (t budgetTable) where(limit int64) (string, []any) {
	var parts []string
	var args []any
	if t.filter != "" {
		parts = append(parts, t.filter)
	}
	if limit != math.MaxInt64 {
		parts = append(parts, t.tsCol+" < ?")
		args = append(args, limit)
	}
	if len(parts) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(parts, " AND "), args
}

func (db *DB) countRows(ctx context.Context, t budgetTable, limit int64) (int64, error) {
	cond, args := t.where(limit)
	var n int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t.table+` WHERE `+cond, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("telemetry: count %s: %w", t.table, err)
	}
	return n, nil
}

// Retention windows the growth forecast needs for rows that are about to expire anyway.
type growthWindows struct{ logs, raw, minute, hour, traffic, samples time.Duration }

func (db *DB) growthWindows(logRetention time.Duration) growthWindows {
	cfg := db.tierConfig()
	return growthWindows{logs: logRetention, raw: cfg.RawRetention, minute: cfg.MinuteRetention, hour: cfg.HourRetention,
		traffic: TrafficRetentionFromEnv(cfg.MinuteRetention), samples: SampleRetentionFromEnv()}
}

func (w growthWindows) of(t budgetTable) time.Duration {
	switch {
	case t.table == "metric_samples":
		return w.raw
	case t.filter == "tier = 60":
		return w.minute
	case t.filter == "tier = 3600":
		return w.hour
	case t.table == "request_samples":
		return w.samples
	case t.source == SourceRequests:
		return w.traffic
	}
	return w.logs
}

// DailyGrowth estimates net bytes added per day: rows written in the last day minus rows expiring in the next.
func (db *DB) DailyGrowth(ctx context.Context, u DiskUsage, logRetention time.Duration) (map[string]int64, error) {
	now := db.now()
	windows := db.growthWindows(logRetention)
	net := map[string]int64{}
	for _, t := range budgetTables {
		unit := func(at time.Time) int64 {
			if t.nanos {
				return at.UnixNano()
			}
			return at.Unix()
		}
		cond, _ := t.where(math.MaxInt64)
		var written, expiring int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t.table+` WHERE `+cond+` AND `+t.tsCol+` >= ?`,
			unit(now.Add(-usageWindow))).Scan(&written); err != nil {
			return nil, fmt.Errorf("telemetry: growth of %s: %w", t.table, err)
		}
		if keep := windows.of(t); keep > usageWindow {
			n, err := db.countRows(ctx, t, unit(now.Add(-keep+usageWindow)))
			if err != nil {
				return nil, err
			}
			expiring = n
		}
		net[t.source] += written - expiring
	}
	out := map[string]int64{}
	for source, rows := range net {
		s := u.Source(source)
		if rows > 0 && s.Rows > 0 {
			out[source] = int64(float64(rows) * float64(s.Bytes) / float64(s.Rows))
		}
	}
	return out, nil
}
