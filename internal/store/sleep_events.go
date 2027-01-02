package store

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// Sleep event kinds and reasons recorded in sleep_events (migrations/0790).
const (
	SleepEventSlept      = "slept"
	SleepEventWoke       = "woke"
	SleepEventEnabled    = "enabled"
	SleepEventDisabled   = "disabled"
	SleepEventWakeFailed = "wake_failed"
	// SleepEventChanged marks a settings change while sleep stays on; Detail names each one.
	SleepEventChanged = "changed"

	SleepReasonIdleTimeout = "idle_timeout"
	SleepReasonManual      = "manual"
	SleepReasonRequest     = "request"
	SleepReasonSchedule    = "schedule"
	SleepReasonDeploy      = "deploy"
	SleepReasonAPI         = "api"
	SleepReasonPort        = "port"
	SleepReasonCapped      = "capped"
	// SleepReasonStack marks a service woken because another service of its app was.
	SleepReasonStack = "stack"
	// SleepReasonPredicted marks a wake made ahead of an expected visit.
	SleepReasonPredicted = "predicted"

	SleepResourceApp      = "app"
	SleepResourceDatabase = "database"

	EnvSleepEventsKeep     = "APP_SLEEP_EVENTS_KEEP"
	defaultSleepEventsKeep = 500
	sleepEventListLimit    = 100
	sleepEventMaxLimit     = 1000
)

// SleepEvent is one entry of a resource's sleep history; ServiceName holds the app or database name. DurationSeconds is how
// long the app had slept (woke rows), WakeLatencyMs how long a wake took to
// become healthy; both are nil when unknown. TriggerSource is a coarse label,
// never a client address.
type SleepEvent struct {
	ID int64
	// ResourceKind is SleepResourceApp when empty.
	ResourceKind    string
	ServiceName     string
	Kind            string
	At              time.Time
	Reason          string
	IdleMinutes     int
	TriggerPath     string
	TriggerSource   string
	Detail          string
	DurationSeconds *int64
	WakeLatencyMs   *int64
	Actor           string
	// MemoryBytes and CPUPercent are the app's measured use before a sleep (slept rows), nil when unsampled.
	// For a nap MemoryBytes is what the reclaim freed, nil when nothing was.
	MemoryBytes *int64
	CPUPercent  *float64
	// AppReadyMs and RouteMs are the timed parts of a wake (woke rows).
	AppReadyMs *int64
	RouteMs    *int64
}

func sleepEventsKeep() int {
	if n, err := strconv.Atoi(os.Getenv(EnvSleepEventsKeep)); err == nil && n > 0 {
		return n
	}
	return defaultSleepEventsKeep
}

// AddSleepEvent stores e and trims the app's history to the retention bound.
// It returns the new row's ID.
func (db *DB) AddSleepEvent(ctx context.Context, e SleepEvent) (int64, error) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if e.Actor == "" {
		e.Actor = "system"
	}
	if e.ResourceKind == "" {
		e.ResourceKind = SleepResourceApp
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO sleep_events (service_name, kind, at, reason, idle_minutes, trigger_path, trigger_source, detail, duration_seconds, wake_latency_ms, actor, resource_kind, memory_bytes, cpu_percent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, e.ServiceName, e.Kind, e.At.UTC().Format(appEventTimeFormat), e.Reason, e.IdleMinutes, e.TriggerPath, e.TriggerSource, e.Detail, e.DurationSeconds, e.WakeLatencyMs, e.Actor, e.ResourceKind, e.MemoryBytes, e.CPUPercent)
	if err != nil {
		return 0, fmt.Errorf("store: add sleep event for %q: %w", e.ServiceName, err)
	}
	id, _ := res.LastInsertId()
	if e.Kind == SleepEventWakeFailed && e.ResourceKind == SleepResourceApp {
		db.noteWakeFailed(ctx, e.ServiceName, e.Detail)
	}
	_, err = db.ExecContext(ctx, `
		DELETE FROM sleep_events WHERE service_name = ? AND resource_kind = ? AND id NOT IN (
			SELECT id FROM sleep_events WHERE service_name = ? AND resource_kind = ? ORDER BY at DESC, id DESC LIMIT ?)
	`, e.ServiceName, e.ResourceKind, e.ServiceName, e.ResourceKind, sleepEventsKeep())
	if err != nil {
		return id, fmt.Errorf("store: trim sleep events for %q: %w", e.ServiceName, err)
	}
	return id, nil
}

// RecordWakeFailure adds a wake_failed row for the wake that happened at or after
// since, with that wake's reason. It does nothing when there was no wake or the
// failure is already recorded, and reports whether it added a row.
func (db *DB) RecordWakeFailure(ctx context.Context, name, detail string, since time.Time) (bool, error) {
	// Sleep state times are stored to the second.
	from := since.Truncate(time.Second).UTC().Format(appEventTimeFormat)
	res, err := db.ExecContext(ctx, `
		INSERT INTO sleep_events (service_name, kind, at, reason, detail, actor, resource_kind)
		SELECT service_name, ?, ?, reason, ?, 'system', resource_kind FROM sleep_events
		WHERE service_name = ? AND resource_kind = ? AND kind = ? AND at >= ?
		AND NOT EXISTS (SELECT 1 FROM sleep_events WHERE service_name = ? AND resource_kind = ? AND kind = ? AND at >= ?)
		ORDER BY at DESC, id DESC LIMIT 1
	`, SleepEventWakeFailed, time.Now().UTC().Format(appEventTimeFormat), secretmask.Mask(detail),
		name, SleepResourceApp, SleepEventWoke, from,
		name, SleepResourceApp, SleepEventWakeFailed, from)
	if err != nil {
		return false, fmt.Errorf("store: record wake failure for %q: %w", name, err)
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		db.noteWakeFailed(ctx, name, detail)
		if err := db.recordRequestedWakeFailure(ctx, name, detail, from); err != nil {
			return true, err
		}
	}
	return n > 0, nil
}

// SetSleepEventLatency records how long a wake took to become healthy.
func (db *DB) SetSleepEventLatency(ctx context.Context, id int64, latencyMs int64) error {
	if _, err := db.ExecContext(ctx, `UPDATE sleep_events SET wake_latency_ms = ? WHERE id = ?`, latencyMs, id); err != nil {
		return fmt.Errorf("store: set sleep event latency: %w", err)
	}
	return nil
}

// SetNapFreedMemory records what a nap's reclaim freed on name's open slept
// event, only when that sleep began by napAt, so a later nap is never written.
func (db *DB) SetNapFreedMemory(ctx context.Context, name string, napAt time.Time, freed int64) (bool, error) {
	res, err := db.ExecContext(ctx, `
		UPDATE sleep_events SET memory_bytes = ? WHERE kind = ? AND memory_bytes IS NULL AND id = (
			SELECT id FROM sleep_events WHERE service_name = ? AND resource_kind = ? AND kind IN (?, ?) ORDER BY at DESC, id DESC LIMIT 1) AND at <= ?
	`, freed, SleepEventSlept, name, SleepResourceApp, SleepEventSlept, SleepEventWoke, napAt.UTC().Format(appEventTimeFormat))
	if err != nil {
		return false, fmt.Errorf("store: set nap freed memory for %q: %w", name, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ListSleepEvents returns name's events newest first, at or after since when
// non-zero. limit is clamped to a sane page.
func (db *DB) ListSleepEvents(ctx context.Context, name string, since time.Time, limit int) ([]SleepEvent, error) {
	return db.querySleepEvents(ctx, SleepResourceApp, name, since, limit, true)
}

// ListDatabaseSleepEvents is ListSleepEvents for a managed database.
func (db *DB) ListDatabaseSleepEvents(ctx context.Context, name string, since time.Time, limit int) ([]SleepEvent, error) {
	return db.querySleepEvents(ctx, SleepResourceDatabase, name, since, limit, true)
}

// ListSleepEventsAsc is ListSleepEvents oldest first, for interval math.
func (db *DB) ListSleepEventsAsc(ctx context.Context, name string, since time.Time) ([]SleepEvent, error) {
	return db.querySleepEvents(ctx, SleepResourceApp, name, since, sleepEventMaxLimit*10, false)
}

func (db *DB) querySleepEvents(ctx context.Context, resourceKind, name string, since time.Time, limit int, desc bool) ([]SleepEvent, error) {
	if limit <= 0 {
		limit = sleepEventListLimit
	}
	q := `SELECT id, service_name, kind, at, reason, idle_minutes, trigger_path, trigger_source, detail, duration_seconds, wake_latency_ms, actor, resource_kind, memory_bytes, cpu_percent, app_ready_ms, route_ms FROM sleep_events WHERE service_name = ? AND resource_kind = ?`
	args := []any{name, resourceKind}
	if !since.IsZero() {
		q += ` AND at >= ?`
		args = append(args, since.UTC().Format(appEventTimeFormat))
	}
	if desc {
		q += ` ORDER BY at DESC, id DESC LIMIT ?`
	} else {
		q += ` ORDER BY at ASC, id ASC LIMIT ?`
	}
	args = append(args, min(limit, sleepEventMaxLimit*10))
	rows, err := db.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list sleep events for %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []SleepEvent
	for rows.Next() {
		var e SleepEvent
		var at string
		if err := rows.Scan(&e.ID, &e.ServiceName, &e.Kind, &at, &e.Reason, &e.IdleMinutes, &e.TriggerPath, &e.TriggerSource, &e.Detail, &e.DurationSeconds, &e.WakeLatencyMs, &e.Actor, &e.ResourceKind, &e.MemoryBytes, &e.CPUPercent, &e.AppReadyMs, &e.RouteMs); err != nil {
			return nil, fmt.Errorf("store: scan sleep event: %w", err)
		}
		if e.At, err = time.Parse(appEventTimeFormat, at); err != nil {
			return nil, fmt.Errorf("store: parse sleep event time: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LastSleepStateEventBefore returns the newest slept or woke event strictly
// before t, or nil. It tells whether an app was already asleep at a window start.
func (db *DB) LastSleepStateEventBefore(ctx context.Context, name string, t time.Time) (*SleepEvent, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT kind, at, memory_bytes, cpu_percent FROM sleep_events WHERE service_name = ? AND resource_kind = 'app' AND kind IN ('slept','woke') AND at < ? ORDER BY at DESC, id DESC LIMIT 1`,
		name, t.UTC().Format(appEventTimeFormat))
	if err != nil {
		return nil, fmt.Errorf("store: last sleep state event for %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var e SleepEvent
	var at string
	if err := rows.Scan(&e.Kind, &at, &e.MemoryBytes, &e.CPUPercent); err != nil {
		return nil, fmt.Errorf("store: scan sleep state event: %w", err)
	}
	var perr error
	e.ServiceName = name
	e.At, perr = time.Parse(appEventTimeFormat, at)
	if perr != nil {
		return nil, fmt.Errorf("store: parse sleep state event time: %w", perr)
	}
	return &e, nil
}
