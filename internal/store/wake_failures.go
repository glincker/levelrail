package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// stackFailurePrefix opens the failure copied to the requested app, naming the service that failed.
const stackFailurePrefix = "stack member %q failed to wake: "

// recordRequestedWakeFailure copies a companion's failed wake to the app whose
// wake started it, unless that app already has a failure for that wake.
func (db *DB) recordRequestedWakeFailure(ctx context.Context, member, detail, from string) error {
	var app, reason string
	err := db.QueryRowContext(ctx, `
		SELECT r.service_name, r.reason FROM sleep_events c
		JOIN sleep_events r ON r.at = c.at AND r.resource_kind = c.resource_kind AND r.kind = c.kind AND r.reason <> c.reason
		JOIN desired_services cs ON cs.name = c.service_name AND cs.app_id <> ''
		JOIN desired_services rs ON rs.name = r.service_name AND rs.app_id = cs.app_id
		WHERE c.service_name = ? AND c.resource_kind = ? AND c.kind = ? AND c.reason = ? AND c.at >= ?
		AND NOT EXISTS (SELECT 1 FROM sleep_events f WHERE f.service_name = r.service_name AND f.resource_kind = r.resource_kind AND f.kind = ? AND f.at >= r.at)
		ORDER BY c.at DESC, r.id DESC LIMIT 1
	`, member, SleepResourceApp, SleepEventWoke, SleepReasonStack, from, SleepEventWakeFailed).Scan(&app, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: find requested app for %q wake failure: %w", member, err)
	}
	_, err = db.AddSleepEvent(ctx, SleepEvent{ServiceName: app, Kind: SleepEventWakeFailed, Reason: reason, Detail: fmt.Sprintf(stackFailurePrefix, member) + secretmask.Mask(detail)})
	return err
}

// onePerStackFailure drops a member's entry when the requested app's entry already names it.
func onePerStackFailure(in []FailedWake) []FailedWake {
	var out []FailedWake
	for _, f := range in {
		prefix := fmt.Sprintf(stackFailurePrefix, f.ServiceName)
		named := false
		for _, other := range in {
			named = named || strings.HasPrefix(other.Detail, prefix)
		}
		if !named {
			out = append(out, f)
		}
	}
	return out
}

// WakeHeldDetail opens the detail of a wake refused because the app's saved changes wait for approval.
const WakeHeldDetail = "app has saved changes waiting for approval"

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
// or after since and has no healthy wake after it. A held wake counts only during
// the sleep it was refused in: starting the app by hand records no timed wake.
func (db *DB) ListFailedWakes(ctx context.Context, since time.Time) ([]FailedWake, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT f.service_name, f.detail, f.at FROM sleep_events f
		JOIN app_sleep a ON a.service_name = f.service_name AND a.idle_minutes > 0
		WHERE f.resource_kind = 'app' AND f.kind = 'wake_failed' AND f.at >= ?
		AND f.at > `+fmt.Sprintf(lastGoodWake, "f.service_name")+`
		AND (instr(f.detail, ?) = 0 OR (a.sleeping = 1 AND f.at >= a.since
			AND NOT EXISTS (SELECT 1 FROM desired_services s WHERE s.name = f.service_name AND s.suspended = 0)))
		ORDER BY f.service_name, f.at DESC, f.id DESC
	`, since.UTC().Format(appEventTimeFormat), WakeHeldDetail)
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
	return onePerStackFailure(out), rows.Err()
}
