package store

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// lastGoodWake is the newest wake that became healthy; failures after it are one episode.
const lastGoodWake = `COALESCE((SELECT MAX(at) FROM sleep_events g WHERE g.service_name = %s AND g.resource_kind = 'app' AND g.kind = 'woke' AND g.wake_latency_ms IS NOT NULL), '')`

// FailedWake is an app whose last wake attempt failed and has not recovered.
type FailedWake struct {
	ServiceName string
	Detail      string
	At          time.Time
}

// noteWakeFailed is the one hook every wake_failed row passes through. It adds a
// single timeline entry per failing episode, so retries on each request stay quiet.
func (db *DB) noteWakeFailed(ctx context.Context, name, detail string) {
	// ref: 93065ffbdc42
	var seen int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_events WHERE app_name = ? AND kind = ? AND created_at > `+
		fmt.Sprintf(lastGoodWake, "?"), name, AppEventWakeFailed, name).Scan(&seen)
	if err == nil && seen == 0 {
		err = db.AddAppEvent(ctx, AppEvent{AppName: name, Kind: AppEventWakeFailed, Actor: "system", Title: "Wake failed", Detail: detail})
	}
	if err != nil {
		slog.Warn("store: record wake failure timeline entry failed", slog.String("app", name), slog.String("error", err.Error()))
	}
}

// ListFailedWakes returns apps with sleep enabled whose newest failed wake is at
// or after since and has no healthy wake after it.
func (db *DB) ListFailedWakes(ctx context.Context, since time.Time) ([]FailedWake, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT f.service_name, f.detail, f.at FROM sleep_events f
		JOIN app_sleep a ON a.service_name = f.service_name AND a.idle_minutes > 0
		WHERE f.resource_kind = 'app' AND f.kind = 'wake_failed' AND f.at >= ?
		AND f.at > `+fmt.Sprintf(lastGoodWake, "f.service_name")+`
		ORDER BY f.service_name, f.at DESC, f.id DESC
	`, since.UTC().Format(appEventTimeFormat))
	if err != nil {
		return nil, fmt.Errorf("store: list failed wakes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []FailedWake
	for rows.Next() {
		var f FailedWake
		var at string
		if err := rows.Scan(&f.ServiceName, &f.Detail, &at); err != nil {
			return nil, fmt.Errorf("store: scan failed wake: %w", err)
		}
		if len(out) > 0 && out[len(out)-1].ServiceName == f.ServiceName {
			continue
		}
		if f.At, err = time.Parse(appEventTimeFormat, at); err != nil {
			return nil, fmt.Errorf("store: parse failed wake time: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
