package store

import (
	"context"
	"errors"
	"fmt"
)

// EventRestoreLeftStopped titles the event of an app that a database restore stopped and nothing started again.
const EventRestoreLeftStopped = "Left stopped after a database restore"

const (
	restorePauseActive = "paused"
	restorePauseLeft   = "left"

	startHeldRestorePause = "a restore of a database this app uses is running, wait until it ends"
	restoreCutOffDetail   = "The control plane restarted during the restore. Check the database, then start the app."

	// Both are read inside an UPDATE of desired_services and take the id of the restore that starts the app, or "".
	startHeldByRestorePause = `EXISTS (SELECT 1 FROM restore_app_pauses p WHERE p.service_name = desired_services.name
		AND p.state = '` + restorePauseActive + `' AND p.restore_id <> ?)`
	restorePauseMayStart = `EXISTS (SELECT 1 FROM restore_app_pauses p WHERE p.service_name = desired_services.name
		AND p.state = '` + restorePauseActive + `' AND p.resume = 1 AND p.restore_id = ?)`
)

type restorePauseKey struct{}

// WithRestorePause marks the stop and the start that database restore id makes itself. Any other stop is
// one by hand, which the end of the restore must not undo, and any other start is refused.
func WithRestorePause(ctx context.Context, id string) context.Context {
	// ref: 21f011ab6613
	return context.WithValue(ctx, restorePauseKey{}, id)
}

func restorePauseOf(ctx context.Context) string {
	id, _ := ctx.Value(restorePauseKey{}).(string)
	return id
}

// PauseAppForRestore holds app stopped until EndRestoreAppPause. Call it before stopping the app: only an
// app that is up, or that another restore stopped, is started again.
func (db *DB) PauseAppForRestore(ctx context.Context, id, app string) error {
	res, err := db.ExecContext(ctx, `
		INSERT INTO restore_app_pauses (restore_id, service_name, resume, state)
		SELECT ?, s.name, s.suspended = 0 OR EXISTS (SELECT 1 FROM restore_app_pauses p WHERE p.service_name = s.name AND p.state = ? AND p.resume = 1), ?
		FROM desired_services s WHERE s.name = ?`, id, restorePauseActive, restorePauseActive, app)
	if err != nil {
		return fmt.Errorf("store: pause %q for restore %q: %w", app, id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrServiceNotFound)
	}
	return nil
}

// RestorePauseStarts reports whether the end of restore id has to start app: it was up before, nobody
// stopped it by hand since and no other restore holds it.
func (db *DB) RestorePauseStarts(ctx context.Context, id, app string) (bool, error) {
	var starts bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM restore_app_pauses WHERE service_name = ? AND state = ? AND resume = 1 AND restore_id = ?)
		AND NOT EXISTS (SELECT 1 FROM restore_app_pauses WHERE service_name = ? AND state = ? AND restore_id <> ?)`,
		app, restorePauseActive, id, app, restorePauseActive, id).Scan(&starts)
	if err != nil {
		return false, fmt.Errorf("store: read pause of %q for restore %q: %w", app, id, err)
	}
	return starts, nil
}

// EndRestoreAppPause lets app start again. left keeps it on the restore's history as left stopped.
func (db *DB) EndRestoreAppPause(ctx context.Context, id, app string, left bool) error {
	query, args := `DELETE FROM restore_app_pauses WHERE restore_id = ? AND service_name = ?`, []any{id, app}
	if left {
		query, args = `UPDATE restore_app_pauses SET state = ? WHERE restore_id = ? AND service_name = ?`, []any{restorePauseLeft, id, app}
	}
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("store: end pause of %q for restore %q: %w", app, id, err)
	}
	return nil
}

// RestorePauseHeld reports whether a running database restore keeps app stopped.
func (db *DB) RestorePauseHeld(ctx context.Context, app string) (bool, error) {
	var held bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM restore_app_pauses WHERE service_name = ? AND state = ? AND restore_id <> ?)`,
		app, restorePauseActive, restorePauseOf(ctx)).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("store: look for a restore that pauses %q: %w", app, err)
	}
	return held, nil
}

// keepStoppedAfterRestore makes a stop by hand outlast the restores that pause app.
func (db *DB) keepStoppedAfterRestore(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `UPDATE restore_app_pauses SET resume = 0 WHERE service_name = ? AND resume = 1`, app); err != nil {
		return fmt.Errorf("store: keep %q stopped after its restore: %w", app, err)
	}
	return nil
}

// ListAppsLeftStopped returns, by restore id, the apps that restores of database left stopped.
func (db *DB) ListAppsLeftStopped(ctx context.Context, database string) (map[string][]string, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT p.restore_id, p.service_name FROM restore_app_pauses p JOIN restore_history h ON h.id = p.restore_id
		WHERE h.database_name = ? AND p.state = ? ORDER BY p.service_name`, database, restorePauseLeft)
	if err != nil {
		return nil, fmt.Errorf("store: list apps left stopped by restores of %q: %w", database, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var id, app string
		if err := rows.Scan(&id, &app); err != nil {
			return nil, fmt.Errorf("store: scan app left stopped by a restore of %q: %w", database, err)
		}
		out[id] = append(out[id], app)
	}
	return out, rows.Err()
}

type cutOffPause struct {
	restoreID, app  string
	stopped, asleep bool
}

// settlePausedRestores ends the pauses of a previous process and leaves an event on every app that is
// still down for one. No app is started: the database may be half restored. For the same reason an app
// that slept is stopped now, or traffic would wake it. Call it before the restores are settled.
func (db *DB) settlePausedRestores(ctx context.Context) error {
	pauses, err := db.listCutOffPauses(ctx)
	if err != nil {
		return err
	}
	told := map[string]bool{}
	var errs []error
	for _, p := range pauses {
		left := p.stopped || p.asleep
		if left && !told[p.app] {
			if err := db.AddAppEvent(ctx, AppEvent{AppName: p.app, Kind: AppEventSuspend, Actor: "system", Title: EventRestoreLeftStopped, Detail: restoreCutOffDetail}); err != nil {
				errs = append(errs, err)
				continue
			}
			told[p.app] = true
		}
		if p.asleep {
			if _, err := db.ExecContext(ctx, `UPDATE app_sleep SET sleeping = 0 WHERE service_name = ?`, p.app); err != nil {
				errs = append(errs, fmt.Errorf("store: end sleep of %q after a cut off restore: %w", p.app, err))
				continue
			}
		}
		errs = append(errs, db.EndRestoreAppPause(ctx, p.restoreID, p.app, left))
	}
	return errors.Join(errs...)
}

func (db *DB) listCutOffPauses(ctx context.Context) ([]cutOffPause, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT p.restore_id, p.service_name, s.suspended = 1 AND p.resume = 1,
			s.suspended = 1 AND COALESCE(a.sleeping, 0) = 1
			AND EXISTS (SELECT 1 FROM restore_history h WHERE h.id = p.restore_id AND h.status = 'running')
		FROM restore_app_pauses p JOIN desired_services s ON s.name = p.service_name
		LEFT JOIN app_sleep a ON a.service_name = p.service_name
		WHERE p.state = ? ORDER BY p.service_name, p.restore_id`, restorePauseActive)
	if err != nil {
		return nil, fmt.Errorf("store: list pauses of cut off restores: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []cutOffPause
	for rows.Next() {
		var p cutOffPause
		if err := rows.Scan(&p.restoreID, &p.app, &p.stopped, &p.asleep); err != nil {
			return nil, fmt.Errorf("store: scan pause of a cut off restore: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
