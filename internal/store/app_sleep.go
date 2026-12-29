package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// AppSleep is one app's sleep-when-idle setting (migrations/0379_app_sleep.sql).
// IdleMinutes 0 or a missing row means the app never sleeps.
type AppSleep struct {
	ServiceName string
	IdleMinutes int
	Sleeping    bool
	// HoldRequests makes a request that wakes the app wait for it (function mode).
	HoldRequests bool
	// HoldPageLoads makes a browser page load wait for the app when the wake is expected to fit.
	HoldPageLoads bool
	// WakingScreen is WakingScreenAuto, WakingScreenNever or WakingScreenAlways.
	WakingScreen string
	// Mode is SleepModeDeep or SleepModeNap.
	Mode string
	// IgnorePaths are request routes that never count as traffic; nil uses the defaults.
	IgnorePaths []string
	// PortWake lets a connection to a pinned host port wake the app.
	PortWake bool
	// WakeError is the last failed wake, cleared by the next successful one.
	WakeError string
	Since     time.Time
	// StackMembers are the services the last stack sleep stopped; empty when it slept alone.
	StackMembers []string
	// StackUnrecorded marks a row asleep since before stack members were recorded.
	StackUnrecorded bool
}

const appSleepColumns = `idle_minutes, sleeping, hold_requests, since, ignore_paths, port_wake, wake_error, stack_members, hold_page_loads, sleep_mode, waking_screen`

func scanAppSleep(a *AppSleep, scan func(dest ...any) error) error {
	var sleeping, hold, portWake, pages int
	var since, paths, members string
	if err := scan(&a.IdleMinutes, &sleeping, &hold, &since, &paths, &portWake, &a.WakeError, &members, &pages, &a.Mode, &a.WakingScreen); err != nil {
		return err
	}
	a.Sleeping, a.HoldRequests, a.PortWake = sleeping != 0, hold != 0, portWake != 0
	a.HoldPageLoads = a.WakingScreen != WakingScreenAlways
	if err := json.Unmarshal([]byte(paths), &a.IgnorePaths); err != nil {
		return fmt.Errorf("ignore_paths: %w", err)
	}
	a.StackUnrecorded = members == "null"
	if err := json.Unmarshal([]byte(members), &a.StackMembers); err != nil {
		return fmt.Errorf("stack_members: %w", err)
	}
	t, err := time.Parse(time.RFC3339, since)
	if err != nil {
		return err
	}
	a.Since = t
	return nil
}

// SetAppSleepOptions updates ignore_paths and port_wake for an app that has a
// sleep setting; a nil argument leaves that field as it is.
func (db *DB) SetAppSleepOptions(ctx context.Context, serviceName string, ignorePaths []string, portWake *bool, now time.Time) error {
	ts := now.UTC().Format(time.RFC3339)
	if ignorePaths != nil {
		b, err := json.Marshal(ignorePaths)
		if err != nil {
			return fmt.Errorf("store: set app sleep ignore paths for %q: %w", serviceName, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE app_sleep SET ignore_paths = ?, updated_at = ? WHERE service_name = ?`, string(b), ts, serviceName); err != nil {
			return fmt.Errorf("store: set app sleep ignore paths for %q: %w", serviceName, err)
		}
	}
	if portWake != nil {
		if _, err := db.ExecContext(ctx, `UPDATE app_sleep SET port_wake = ?, updated_at = ? WHERE service_name = ?`, *portWake, ts, serviceName); err != nil {
			return fmt.Errorf("store: set app sleep port wake for %q: %w", serviceName, err)
		}
	}
	return nil
}

// SetAppSleepWakeError records why the last wake failed, or clears it with "".
func (db *DB) SetAppSleepWakeError(ctx context.Context, serviceName, msg string, now time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE app_sleep SET wake_error = ?, updated_at = ? WHERE service_name = ?`, msg, now.UTC().Format(time.RFC3339), serviceName)
	if err != nil {
		return fmt.Errorf("store: set app sleep wake error for %q: %w", serviceName, err)
	}
	return nil
}

// ServicesWithActiveDeploy returns the apps that have a deploy, build or
// rollback running or queued right now.
func (db *DB) ServicesWithActiveDeploy(ctx context.Context) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT service_name FROM deploy_attempts WHERE status IN (?, ?)`, DeployAttemptStatusRunning, DeployAttemptStatusQueued)
	if err != nil {
		return nil, fmt.Errorf("store: list active deploys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("store: list active deploys: %w", err)
		}
		out[n] = true
	}
	return out, rows.Err()
}

// SetAppSleepIdle enables (minutes > 0) or disables (0) sleeping and resets the idle baseline.
func (db *DB) SetAppSleepIdle(ctx context.Context, serviceName string, minutes int, now time.Time) error {
	ts := now.UTC().Format(time.RFC3339)
	_, err := db.ExecContext(ctx, `
		INSERT INTO app_sleep (service_name, idle_minutes, sleeping, since, updated_at) VALUES (?, ?, 0, ?, ?)
		ON CONFLICT(service_name) DO UPDATE SET idle_minutes = excluded.idle_minutes, since = excluded.since, updated_at = excluded.updated_at
	`, serviceName, minutes, ts, ts)
	if err != nil {
		return fmt.Errorf("store: set app sleep for %q: %w", serviceName, err)
	}
	return nil
}

// SetAppSleepHold turns function mode on or off for an app that has a sleep setting.
func (db *DB) SetAppSleepHold(ctx context.Context, serviceName string, hold bool, now time.Time) error {
	res, err := db.ExecContext(ctx, `UPDATE app_sleep SET hold_requests = ?, updated_at = ? WHERE service_name = ?`, hold, now.UTC().Format(time.RFC3339), serviceName)
	if err != nil {
		return fmt.Errorf("store: set app sleep hold for %q: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set app sleep hold for %q: no sleep setting", serviceName)
	}
	return nil
}

// Waking screen choices: auto holds page loads when wakes are fast enough, never
// holds every request, always shows browsers the waking page at once.
const (
	WakingScreenAuto   = "auto"
	WakingScreenNever  = "never"
	WakingScreenAlways = "always"
)

// SetAppSleepHoldPages is the older form of the waking screen: off means always,
// on leaves always and keeps any other choice.
func (db *DB) SetAppSleepHoldPages(ctx context.Context, serviceName string, hold bool, now time.Time) error {
	res, err := db.ExecContext(ctx, `
		UPDATE app_sleep SET hold_page_loads = ?, updated_at = ?,
			waking_screen = CASE WHEN NOT ? THEN ? WHEN waking_screen = ? THEN ? ELSE waking_screen END
		WHERE service_name = ?`,
		hold, now.UTC().Format(time.RFC3339), hold, WakingScreenAlways, WakingScreenAlways, WakingScreenAuto, serviceName)
	if err != nil {
		return fmt.Errorf("store: set app sleep hold pages for %q: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set app sleep hold pages for %q: no sleep setting", serviceName)
	}
	return nil
}

// SetAppSleepWakingScreen picks the waking screen, keeping hold_page_loads in step.
func (db *DB) SetAppSleepWakingScreen(ctx context.Context, serviceName, screen string, now time.Time) error {
	res, err := db.ExecContext(ctx, `UPDATE app_sleep SET waking_screen = ?, hold_page_loads = ?, updated_at = ? WHERE service_name = ?`,
		screen, screen != WakingScreenAlways, now.UTC().Format(time.RFC3339), serviceName)
	if err != nil {
		return fmt.Errorf("store: set app sleep waking screen for %q: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set app sleep waking screen for %q: no sleep setting", serviceName)
	}
	return nil
}

// SetAppSleeping records that serviceName went to sleep or woke, and resets the idle baseline.
func (db *DB) SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error {
	// Sub-second, so a readiness pass begun just before a wake is not taken for one after it.
	ts := now.UTC().Format(time.RFC3339Nano)
	res, err := db.ExecContext(ctx, `UPDATE app_sleep SET sleeping = ?, since = ?, updated_at = ?, wake_error = CASE WHEN ? THEN wake_error ELSE '' END WHERE service_name = ?`, sleeping, ts, ts, sleeping, serviceName)
	if err != nil {
		return fmt.Errorf("store: set app sleeping for %q: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set app sleeping for %q: no sleep setting", serviceName)
	}
	return nil
}

// SetAppSleepStack records which services a stack sleep of serviceName stopped; nil means it slept alone.
func (db *DB) SetAppSleepStack(ctx context.Context, serviceName string, members []string) error {
	if members == nil {
		members = []string{}
	}
	b, err := json.Marshal(members)
	if err != nil {
		return fmt.Errorf("store: set app sleep stack for %q: %w", serviceName, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE app_sleep SET stack_members = ? WHERE service_name = ?`, string(b), serviceName); err != nil {
		return fmt.Errorf("store: set app sleep stack for %q: %w", serviceName, err)
	}
	return nil
}

// DeleteAppSleep drops serviceName's sleep setting; a missing row is not an error.
func (db *DB) DeleteAppSleep(ctx context.Context, serviceName string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_sleep WHERE service_name = ?`, serviceName); err != nil {
		return fmt.Errorf("store: delete app sleep for %q: %w", serviceName, err)
	}
	return nil
}

// GetAppSleep returns serviceName's row, or a disabled zero value when none exists.
func (db *DB) GetAppSleep(ctx context.Context, serviceName string) (AppSleep, error) {
	a := AppSleep{ServiceName: serviceName, PortWake: true, HoldPageLoads: true, WakingScreen: WakingScreenAuto, Mode: SleepModeDeep}
	err := scanAppSleep(&a, db.reader().QueryRowContext(ctx, `SELECT `+appSleepColumns+` FROM app_sleep WHERE service_name = ?`, serviceName).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return AppSleep{}, fmt.Errorf("store: get app sleep for %q: %w", serviceName, err)
	}
	return a, nil
}

// ListAppSleep returns every app with sleeping enabled.
func (db *DB) ListAppSleep(ctx context.Context) ([]AppSleep, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT service_name, `+appSleepColumns+` FROM app_sleep WHERE idle_minutes > 0 ORDER BY service_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list app sleep: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppSleep
	for rows.Next() {
		var a AppSleep
		err := scanAppSleep(&a, func(dest ...any) error { return rows.Scan(append([]any{&a.ServiceName}, dest...)...) })
		if err != nil {
			return nil, fmt.Errorf("store: list app sleep: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CountAppStreamsByService returns how many TCP/UDP streams target each app.
func (db *DB) CountAppStreamsByService(ctx context.Context) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, `SELECT service_name, COUNT(*) FROM app_streams GROUP BY service_name`)
	if err != nil {
		return nil, fmt.Errorf("store: count app streams: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var n string
		var c int
		if err := rows.Scan(&n, &c); err != nil {
			return nil, fmt.Errorf("store: count app streams: %w", err)
		}
		out[n] = c
	}
	return out, rows.Err()
}

// DeleteAppSleepIfOrphan drops the sleep row only while no desired service
// carries the name, so a delete-then-recreate cannot lose the new row.
func (db *DB) DeleteAppSleepIfOrphan(ctx context.Context, serviceName string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_sleep WHERE service_name = ? AND NOT EXISTS (SELECT 1 FROM desired_services WHERE name = ?)`, serviceName, serviceName); err != nil {
		return fmt.Errorf("store: delete orphan app sleep for %q: %w", serviceName, err)
	}
	return nil
}
