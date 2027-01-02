package store

import (
	"context"
	"fmt"
	"time"
)

// wakeAheadKeep bounds the early wakes kept per app.
const wakeAheadKeep = 200

// WakeAheadWake is one early wake and what came of it.
type WakeAheadWake struct {
	ID                     int64
	ServiceName            string
	WindowStart, WindowEnd time.Time
	WokeAt                 time.Time
	// SleepEventID is the woke row in sleep_events, 0 when the wake failed.
	SleepEventID int64
	Result       string
	// UsedAt is when the app was first used afterwards, zero if not seen.
	UsedAt time.Time
}

func wakeAheadTime(t time.Time) string {
	// ref: 325b1fd47030
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// AddWakeAheadWake stores w and trims the app's older rows.
func (db *DB) AddWakeAheadWake(ctx context.Context, w WakeAheadWake) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO wake_ahead_wakes (service_name, window_start, window_end, woke_at, sleep_event_id, result, used_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		w.ServiceName, wakeAheadTime(w.WindowStart), wakeAheadTime(w.WindowEnd), wakeAheadTime(w.WokeAt), w.SleepEventID, w.Result, wakeAheadTime(w.UsedAt)); err != nil {
		return fmt.Errorf("store: add wake ahead wake for %q: %w", w.ServiceName, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM wake_ahead_wakes WHERE service_name = ? AND id NOT IN (SELECT id FROM wake_ahead_wakes WHERE service_name = ? ORDER BY id DESC LIMIT ?)`,
		w.ServiceName, w.ServiceName, wakeAheadKeep); err != nil {
		return fmt.Errorf("store: trim wake ahead wakes for %q: %w", w.ServiceName, err)
	}
	return nil
}

// SettleWakeAheadWake records the result of one early wake.
func (db *DB) SettleWakeAheadWake(ctx context.Context, id int64, result string, usedAt time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE wake_ahead_wakes SET result = ?, used_at = ? WHERE id = ?`, result, wakeAheadTime(usedAt), id); err != nil {
		return fmt.Errorf("store: settle wake ahead wake %d: %w", id, err)
	}
	return nil
}

// ListWakeAheadWakes returns the app's early wakes, oldest first.
func (db *DB) ListWakeAheadWakes(ctx context.Context, name string) ([]WakeAheadWake, error) {
	return db.queryWakeAheadWakes(ctx, `service_name = ?`, name)
}

// ListWakeAheadWakesByResult returns every app's early wakes with result, oldest first.
func (db *DB) ListWakeAheadWakesByResult(ctx context.Context, result string) ([]WakeAheadWake, error) {
	return db.queryWakeAheadWakes(ctx, `result = ?`, result)
}

func (db *DB) queryWakeAheadWakes(ctx context.Context, where, arg string) ([]WakeAheadWake, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT id, service_name, window_start, window_end, woke_at, sleep_event_id, result, used_at FROM wake_ahead_wakes WHERE `+where+` ORDER BY id`, arg) //nolint:gosec // where is a fixed literal
	if err != nil {
		return nil, fmt.Errorf("store: list wake ahead wakes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []WakeAheadWake
	for rows.Next() {
		var w WakeAheadWake
		var start, end, woke, used string
		if err := rows.Scan(&w.ID, &w.ServiceName, &start, &end, &woke, &w.SleepEventID, &w.Result, &used); err != nil {
			return nil, fmt.Errorf("store: scan wake ahead wake: %w", err)
		}
		// An unreadable time stays zero, which settles the row as unused.
		w.WindowStart, _ = time.Parse(time.RFC3339Nano, start)
		w.WindowEnd, _ = time.Parse(time.RFC3339Nano, end)
		w.WokeAt, _ = time.Parse(time.RFC3339Nano, woke)
		w.UsedAt, _ = time.Parse(time.RFC3339Nano, used)
		out = append(out, w)
	}
	return out, rows.Err()
}

// WakeAheadOutcome is one early wake's result with the recorded start time of
// the wake itself, nil when it was not measured.
type WakeAheadOutcome struct {
	ServiceName   string
	Result        string
	WakeLatencyMs *int64
}

// ListWakeAheadOutcomes returns every app's kept early wakes.
func (db *DB) ListWakeAheadOutcomes(ctx context.Context) ([]WakeAheadOutcome, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT w.service_name, w.result, e.wake_latency_ms FROM wake_ahead_wakes w
		LEFT JOIN sleep_events e ON e.id = w.sleep_event_id AND e.service_name = w.service_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list wake ahead outcomes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []WakeAheadOutcome
	for rows.Next() {
		var o WakeAheadOutcome
		if err := rows.Scan(&o.ServiceName, &o.Result, &o.WakeLatencyMs); err != nil {
			return nil, fmt.Errorf("store: scan wake ahead outcome: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
