package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// GetSleepStatsBatch is GetSleepStats for many apps with a fixed number of statements.
func (db *DB) GetSleepStatsBatch(ctx context.Context, names []string, now time.Time) (map[string]SleepStats, error) {
	out := make(map[string]SleepStats, len(names))
	if len(names) == 0 {
		return out, nil
	}
	encoded, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: sleep stats batch: %w", err)
	}
	list := string(encoded)
	start := now.Add(-sleepWindow30d)
	events, err := db.sleepEventsForApps(ctx, list, start)
	if err != nil {
		return nil, err
	}
	prior, err := db.lastSleepStateForApps(ctx, list, start)
	if err != nil {
		return nil, err
	}
	since, err := db.sleepingSinceForApps(ctx, list)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		p := prior[name]
		if p != nil && p.Kind != SleepEventSlept {
			p = nil
		}
		out[name] = ComputeSleepStats(events[name], p, since[name], now)
	}
	return out, nil
}

func (db *DB) sleepEventsForApps(ctx context.Context, list string, since time.Time) (map[string][]SleepEvent, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT service_name, kind, at, reason, wake_latency_ms, memory_bytes, cpu_percent FROM sleep_events
		WHERE service_name IN (SELECT value FROM json_each(?)) AND resource_kind = ? AND at >= ? ORDER BY service_name, at, id`,
		list, SleepResourceApp, since.UTC().Format(appEventTimeFormat))
	if err != nil {
		return nil, fmt.Errorf("store: sleep events batch: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]SleepEvent{}
	for rows.Next() {
		var e SleepEvent
		var at string
		if err := rows.Scan(&e.ServiceName, &e.Kind, &at, &e.Reason, &e.WakeLatencyMs, &e.MemoryBytes, &e.CPUPercent); err != nil {
			return nil, fmt.Errorf("store: scan sleep event: %w", err)
		}
		if e.At, err = time.Parse(appEventTimeFormat, at); err != nil {
			return nil, fmt.Errorf("store: parse sleep event time: %w", err)
		}
		// Same per app cap as ListSleepEventsAsc.
		if len(out[e.ServiceName]) < sleepEventMaxLimit*10 {
			out[e.ServiceName] = append(out[e.ServiceName], e)
		}
	}
	return out, rows.Err()
}

func (db *DB) lastSleepStateForApps(ctx context.Context, list string, before time.Time) (map[string]*SleepEvent, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT service_name, kind, at, memory_bytes, cpu_percent FROM (
		SELECT service_name, kind, at, memory_bytes, cpu_percent,
			ROW_NUMBER() OVER (PARTITION BY service_name ORDER BY at DESC, id DESC) AS rn
		FROM sleep_events WHERE service_name IN (SELECT value FROM json_each(?)) AND resource_kind = 'app' AND kind IN ('slept','woke') AND at < ?)
		WHERE rn = 1`, list, before.UTC().Format(appEventTimeFormat))
	if err != nil {
		return nil, fmt.Errorf("store: last sleep state batch: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*SleepEvent{}
	for rows.Next() {
		var e SleepEvent
		var at string
		if err := rows.Scan(&e.ServiceName, &e.Kind, &at, &e.MemoryBytes, &e.CPUPercent); err != nil {
			return nil, fmt.Errorf("store: scan sleep state event: %w", err)
		}
		if e.At, err = time.Parse(appEventTimeFormat, at); err != nil {
			return nil, fmt.Errorf("store: parse sleep state event time: %w", err)
		}
		out[e.ServiceName] = &e
	}
	return out, rows.Err()
}

func (db *DB) sleepingSinceForApps(ctx context.Context, list string) (map[string]*time.Time, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT service_name, `+appSleepColumns+` FROM app_sleep WHERE service_name IN (SELECT value FROM json_each(?))`, list)
	if err != nil {
		return nil, fmt.Errorf("store: app sleep batch: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*time.Time{}
	for rows.Next() {
		var a AppSleep
		if err := scanAppSleep(&a, func(dest ...any) error { return rows.Scan(append([]any{&a.ServiceName}, dest...)...) }); err != nil {
			return nil, fmt.Errorf("store: app sleep batch: %w", err)
		}
		if a.Sleeping {
			out[a.ServiceName] = &a.Since
		}
	}
	return out, rows.Err()
}
