package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// A volume move or volume restore that a restart cut off while its app was stopped. The error text is the mark that a
// person still has to decide, so every way out replaces it. Rows are never reopened by anything but a second cut off.
const (
	MoveCutOffMessage          = "cut off by a control plane restart while the app was stopped, finish it or go back"
	VolumeRestoreCutOffMessage = "cut off by a control plane restart while the app was stopped, put the files back or restore again"
	// VolumeRestoreCutOffEarlyMessage is the same for a restore that still downloaded its backup.
	VolumeRestoreCutOffEarlyMessage = "cut off by a control plane restart while the backup was downloaded, nothing was changed"
	// VolumeRestoreDownloadingMessage is on a running restore until it touches the volume. Its absence proves nothing.
	VolumeRestoreDownloadingMessage = "downloading the backup, nothing was changed yet"

	moveCutOffAppFineMessage = "cut off by a control plane restart, the app was not left stopped by it"
	stepCutOffMessage        = "cut off by a control plane restart"
	moveStepUpdatePlacement  = "update_placement"
	moveStepStopApp          = "stop_app"
)

// Kinds of InterruptedWork.
const (
	InterruptedMove          = "move"
	InterruptedVolumeRestore = "volume_restore"
)

// ErrInterruptedWorkChanged means the row is no longer waiting for a decision: somebody else is on it or ended it.
var ErrInterruptedWorkChanged = errors.New("store: this interrupted work is no longer waiting")

// ErrStartHeldByVolumeWork refuses to start an app whose volumes are being moved or restored, or may be half filled.
var ErrStartHeldByVolumeWork = errors.New("store: the app must stay stopped")

// ErrVolumeRestoreWaiting means a cut off volume restore of the app waits for a decision.
var ErrVolumeRestoreWaiting = errors.New("store: a cut off volume restore of this app waits for a decision")

const (
	startHeldRunning = "a move or a volume restore of this app is running, wait until it ends"
	startHeldWaiting = "a restart cut off a volume restore of this app, so its files may be incomplete: decide on the app's Storage page or with \"recover interrupted list\" first"

	waitingRestoreRow = `(w.resource_kind = 'volume' AND w.status = 'failed' AND w.error IN ('` + VolumeRestoreCutOffMessage + `','` + VolumeRestoreCutOffEarlyMessage + `'))`

	// restoredInFull is the newest later restore that replaced every file. A SQLite backup replaces one file
	// only, and one that is no longer on record could be that.
	restoredInFull = `(SELECT n.id FROM restore_history n JOIN backup_history b ON b.id = n.backup_history_id
		WHERE n.resource_kind = w.resource_kind AND n.service_name = w.service_name AND n.volume_name = w.volume_name
		  AND n.rowid > w.rowid AND n.status = 'succeeded'
		  AND NOT (b.object_key LIKE '%.db' OR b.object_key LIKE '%.db.zst' OR b.object_key LIKE '%.db.age' OR b.object_key LIKE '%.db.zst.age')
		ORDER BY n.rowid DESC LIMIT 1)`

	// ofOlderApp is true for work of a deleted app that had the same name.
	ofOlderApp = `EXISTS (SELECT 1 FROM desired_services d JOIN apps a ON a.id = d.app_id AND a.name = d.name
		WHERE d.name = w.service_name AND substr(a.created_at, 1, 19) > substr(w.started_at, 1, 19))`

	undecidedRestore = `(` + waitingRestoreRow + ` AND NOT EXISTS ` + restoredInFull + ` AND NOT ` + ofOlderApp + `)`

	// startHeldByVolumeWork is read inside an UPDATE of desired_services.
	startHeldByVolumeWork = `(EXISTS (SELECT 1 FROM app_volume_moves m WHERE m.service_name = desired_services.name AND m.status = 'running')
		OR EXISTS (SELECT 1 FROM restore_history w WHERE w.service_name = desired_services.name AND w.resource_kind = 'volume'
		  AND (w.status = 'running' OR ` + undecidedRestore + `)))`
)

type volumeWorkStartKey struct{}

// WithVolumeWorkStart lets the move, the restore or the decision that holds an app start it itself.
func WithVolumeWorkStart(ctx context.Context) context.Context {
	// ref: dd40aae57cc0
	return context.WithValue(ctx, volumeWorkStartKey{}, true)
}

func isVolumeWorkStart(ctx context.Context) bool {
	ok, _ := ctx.Value(volumeWorkStartKey{}).(bool)
	return ok
}

// VolumeWorkStartHold says why a stopped app must not be started now, "" when volume work does not hold it.
// A database restore that paused the app holds it too, whoever asks.
func (db *DB) VolumeWorkStartHold(ctx context.Context, app string) (string, error) {
	if paused, err := db.RestorePauseHeld(ctx, app); err != nil {
		return "", err
	} else if paused {
		return startHeldRestorePause, nil
	}
	if isVolumeWorkStart(ctx) {
		return "", nil
	}
	running, err := db.VolumeWorkRunning(ctx, app)
	if err != nil {
		return "", err
	}
	if running {
		return startHeldRunning, nil
	}
	waits, err := db.volumeRestoreWaits(ctx, app)
	if err != nil || !waits {
		return "", err
	}
	return startHeldWaiting, nil
}

func (db *DB) volumeRestoreWaits(ctx context.Context, app string) (bool, error) {
	var waits bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM restore_history w JOIN desired_services s ON s.name = w.service_name
		WHERE w.service_name = ? AND s.suspended = 1 AND `+undecidedRestore+`)`, app).Scan(&waits)
	if err != nil {
		return false, fmt.Errorf("store: look for a waiting volume restore of %q: %w", app, err)
	}
	return waits, nil
}

// InterruptedWork is one cut off move or volume restore whose app is still stopped.
type InterruptedWork struct {
	Kind string
	ID   string
	App  string
	// FromNodeID, ToNodeID and Steps belong to a move.
	FromNodeID string
	ToNodeID   string
	Steps      []AppVolumeMoveStep
	// VolumeName, BackupID and LaterRestoreID belong to a volume restore. LaterRestoreID is a restore of the
	// whole volume that succeeded afterwards.
	VolumeName     string
	BackupID       string
	LaterRestoreID string
	StartedAt      string
	// SettledAt is when the restart was noticed.
	SettledAt string
}

// settleCutOffRestores ends the volume restores a previous process left running with their app stopped. It writes only
// these rows: no app is started and no file is touched.
func (db *DB) settleCutOffRestores(ctx context.Context, now time.Time, settled map[string]int64) error {
	res, err := db.ExecContext(ctx, `
		UPDATE restore_history SET status = 'failed', error = CASE WHEN error = ? THEN ? ELSE ? END, finished_at = ?
		WHERE status = 'running' AND resource_kind = ?
		  AND service_name IN (SELECT name FROM desired_services WHERE suspended = 1)`,
		VolumeRestoreDownloadingMessage, VolumeRestoreCutOffEarlyMessage, VolumeRestoreCutOffMessage,
		now.UTC().Format(time.RFC3339), BackupResourceKindVolume)
	if err != nil {
		return fmt.Errorf("store: settle cut off volume restores: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		settled["restore_history"] += n
	}
	return nil
}

// settleCutOffMoves is settleCutOffRestores for moves, whose rows nothing else ends.
func (db *DB) settleCutOffMoves(ctx context.Context, now time.Time, settled map[string]int64) error {
	at := now.UTC().Format(time.RFC3339)
	rows, err := db.QueryContext(ctx, `
		SELECT id, service_name, from_node_id, to_node_id, status, error, steps, started_at, finished_at
		FROM app_volume_moves WHERE status = 'running'`)
	if err != nil {
		return fmt.Errorf("store: list cut off moves: %w", err)
	}
	moves, err := scanAppVolumeMoves(rows)
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range moves {
		if err := db.settleCutOffMove(ctx, m, at); err != nil {
			errs = append(errs, err)
			continue
		}
		settled["app_volume_moves"]++
	}
	return errors.Join(errs...)
}

func (db *DB) settleCutOffMove(ctx context.Context, m AppVolumeMove, at string) error {
	var node string
	var suspended bool
	err := db.QueryRowContext(ctx, `SELECT node_id, suspended FROM desired_services WHERE name = ?`, m.ServiceName).Scan(&node, &suspended)
	gone := errors.Is(err, sql.ErrNoRows)
	if err != nil && !gone {
		return fmt.Errorf("store: settle cut off move %q: %w", m.ID, err)
	}
	stopped, placed := false, false
	for _, s := range m.Steps {
		stopped = stopped || s.Name == moveStepStopApp
		placed = placed || (s.Name == moveStepUpdatePlacement && s.Status == BackupStatusSucceeded)
	}
	status, msg := BackupStatusFailed, moveCutOffAppFineMessage
	switch {
	case gone:
	case suspended && stopped:
		msg = MoveCutOffMessage
	case !suspended && placed && node == m.ToNodeID:
		// Only the last write was missing: every volume is copied and the app was started on its new server.
		status, msg = BackupStatusSucceeded, ""
	}
	for i := range m.Steps {
		if m.Steps[i].Status != BackupStatusRunning {
			continue
		}
		m.Steps[i].Status, m.Steps[i].FinishedAt = status, at
		if status == BackupStatusFailed {
			m.Steps[i].Error = stepCutOffMessage
		}
	}
	steps := m.Steps
	if steps == nil {
		steps = []AppVolumeMoveStep{}
	}
	raw, err := json.Marshal(steps)
	if err != nil {
		return fmt.Errorf("store: settle cut off move %q: %w", m.ID, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE app_volume_moves SET status = ?, error = ?, steps = ?, finished_at = ? WHERE id = ? AND status = 'running'`,
		status, msg, string(raw), at, m.ID); err != nil {
		return fmt.Errorf("store: settle cut off move %q: %w", m.ID, err)
	}
	return nil
}

// appStartedSince leaves out apps that a person or a wake has started since, so a later stop by hand never brings an
// old item back.
const appStartedSince = `EXISTS (SELECT 1 FROM app_events e WHERE e.app_name = w.service_name AND e.kind IN ('` + AppEventResume + `','` + AppEventWoke + `') AND e.created_at > w.started_at)`

// ListInterruptedWork returns the cut off moves and volume restores whose app is still stopped, of one app or, with an
// empty name, of all. An app has at most one move and one restore per volume here: its newest move, and for a volume
// the oldest restore since its last whole restore, because only that one still saw the files from before.
func (db *DB) ListInterruptedWork(ctx context.Context, app string) ([]InterruptedWork, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT w.id, w.service_name, w.from_node_id, w.to_node_id, w.status, w.error, w.steps, w.started_at, w.finished_at
		FROM app_volume_moves w JOIN desired_services s ON s.name = w.service_name
		WHERE w.status = 'failed' AND w.error = ? AND s.suspended = 1 AND (? = '' OR w.service_name = ?)
		  AND NOT EXISTS (SELECT 1 FROM app_volume_moves n WHERE n.service_name = w.service_name AND n.rowid > w.rowid AND n.status = 'succeeded')
		  AND NOT EXISTS (SELECT 1 FROM app_volume_moves n WHERE n.service_name = w.service_name AND n.rowid > w.rowid AND n.error = w.error)
		  AND NOT `+appStartedSince+` AND NOT `+ofOlderApp+`
		ORDER BY w.service_name`, MoveCutOffMessage, app, app)
	if err != nil {
		return nil, fmt.Errorf("store: list interrupted moves: %w", err)
	}
	moves, err := scanAppVolumeMoves(rows)
	if err != nil {
		return nil, err
	}
	var out []InterruptedWork
	for _, m := range moves {
		out = append(out, InterruptedWork{
			Kind: InterruptedMove, ID: m.ID, App: m.ServiceName, FromNodeID: m.FromNodeID, ToNodeID: m.ToNodeID,
			Steps: m.Steps, StartedAt: m.StartedAt, SettledAt: m.FinishedAt,
		})
	}
	restores, err := db.interruptedRestores(ctx, app)
	if err != nil {
		return nil, err
	}
	return append(out, restores...), nil
}

func (db *DB) interruptedRestores(ctx context.Context, app string) ([]InterruptedWork, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT w.id, w.service_name, w.volume_name, w.backup_history_id, w.started_at, w.finished_at, COALESCE(`+restoredInFull+`, '')
		FROM restore_history w JOIN desired_services s ON s.name = w.service_name
		WHERE `+waitingRestoreRow+` AND s.suspended = 1 AND (? = '' OR w.service_name = ?) AND NOT `+ofOlderApp+`
		ORDER BY w.service_name, w.volume_name, w.rowid`, app, app)
	if err != nil {
		return nil, fmt.Errorf("store: list interrupted volume restores: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []InterruptedWork
	for rows.Next() {
		w := InterruptedWork{Kind: InterruptedVolumeRestore}
		if err := rows.Scan(&w.ID, &w.App, &w.VolumeName, &w.BackupID, &w.StartedAt, &w.SettledAt, &w.LaterRestoreID); err != nil {
			return nil, fmt.Errorf("store: scan interrupted volume restore: %w", err)
		}
		last := len(out) - 1
		switch {
		case last < 0 || out[last].App != w.App || out[last].VolumeName != w.VolumeName:
			out = append(out, w)
		case out[last].LaterRestoreID != "" && w.LaterRestoreID == "":
			out[last] = w
		}
	}
	return out, rows.Err()
}

// ClaimInterruptedRestore sets a waiting restore back to running, so only one process works on it and a second restart
// makes it wait again by itself, with what is known about its files.
func (db *DB) ClaimInterruptedRestore(ctx context.Context, id string) error {
	defer db.noteChange(ChangeBackups)
	res, err := db.ExecContext(ctx, `UPDATE restore_history SET status = 'running', error = CASE WHEN error = ? THEN ? ELSE '' END, finished_at = ''
		WHERE id = ? AND status = 'failed' AND error IN (?, ?)
		AND NOT EXISTS (SELECT 1 FROM restore_history o WHERE o.resource_kind = restore_history.resource_kind AND o.service_name = restore_history.service_name AND o.status = 'running')
		AND NOT EXISTS (SELECT 1 FROM app_volume_moves m WHERE m.service_name = restore_history.service_name AND m.status = 'running')`,
		VolumeRestoreCutOffEarlyMessage, VolumeRestoreDownloadingMessage, id, VolumeRestoreCutOffMessage, VolumeRestoreCutOffEarlyMessage)
	if err != nil {
		return fmt.Errorf("store: claim interrupted restore %q: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrInterruptedWorkChanged)
	}
	return nil
}

// ReleaseInterruptedRestore makes a claimed restore wait for a decision again.
func (db *DB) ReleaseInterruptedRestore(ctx context.Context, id string, now time.Time) error {
	defer db.noteChange(ChangeBackups)
	res, err := db.ExecContext(ctx, `UPDATE restore_history SET status = 'failed', error = CASE WHEN error = ? THEN ? ELSE ? END, finished_at = ? WHERE id = ? AND status = 'running'`,
		VolumeRestoreDownloadingMessage, VolumeRestoreCutOffEarlyMessage, VolumeRestoreCutOffMessage, now.UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("store: release interrupted restore %q: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrInterruptedWorkChanged)
	}
	return nil
}

// MarkVolumeRestoreChanging takes the proof off a running restore that nothing was changed. The caller must not touch
// the volume when this fails.
func (db *DB) MarkVolumeRestoreChanging(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `UPDATE restore_history SET error = '' WHERE id = ? AND status = 'running'`, id)
	if err != nil {
		return fmt.Errorf("store: mark restore %q: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrRestoreHistoryNotFound)
	}
	return nil
}

// EndInterruptedMoves closes every waiting move of app. note says how it ended.
func (db *DB) EndInterruptedMoves(ctx context.Context, app, note string) error {
	return endInterruptedMoves(ctx, db, app, note)
}

func endInterruptedMoves(ctx context.Context, ex execer, app, note string) error {
	if _, err := ex.ExecContext(ctx, `UPDATE app_volume_moves SET error = ? WHERE service_name = ? AND status = 'failed' AND error = ?`, note, app, MoveCutOffMessage); err != nil {
		return fmt.Errorf("store: end interrupted moves of %q: %w", app, err)
	}
	return nil
}

// EndInterruptedRestores closes every waiting restore of one volume, or with an empty volume of every one of app.
func (db *DB) EndInterruptedRestores(ctx context.Context, app, volume, note string) error {
	defer db.noteChange(ChangeBackups)
	return endInterruptedRestores(ctx, db, app, volume, note)
}

func endInterruptedRestores(ctx context.Context, ex execer, app, volume, note string) error {
	if _, err := ex.ExecContext(ctx, `UPDATE restore_history SET error = ? WHERE resource_kind = ? AND service_name = ? AND (? = '' OR volume_name = ?) AND status = 'failed' AND error IN (?, ?)`,
		note, BackupResourceKindVolume, app, volume, volume, VolumeRestoreCutOffMessage, VolumeRestoreCutOffEarlyMessage); err != nil {
		return fmt.Errorf("store: end interrupted restores of %q: %w", app, err)
	}
	return nil
}

// EndInterruptedWork closes what a start by itself settles: a cut off move, and a restore whose volume was restored in
// full afterwards. Any other restore only ends through a decision.
func (db *DB) EndInterruptedWork(ctx context.Context, app string) error {
	const note = "cut off by a control plane restart, the app was started afterwards"
	if err := db.EndInterruptedMoves(ctx, app, note); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE restore_history SET error = ? WHERE id IN (
		SELECT w.id FROM restore_history w WHERE w.service_name = ? AND `+waitingRestoreRow+` AND EXISTS `+restoredInFull+`)`, note, app); err != nil {
		return fmt.Errorf("store: end settled restores of %q: %w", app, err)
	}
	return nil
}

// VolumeWorkRunning reports whether a move or a volume restore of app runs now.
func (db *DB) VolumeWorkRunning(ctx context.Context, app string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM app_volume_moves WHERE service_name = ? AND status = 'running')
		+ (SELECT COUNT(*) FROM restore_history WHERE resource_kind = ? AND service_name = ? AND status = 'running')`, app, BackupResourceKindVolume, app).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("store: look for running volume work of %q: %w", app, err)
	}
	return n > 0, nil
}

// UnfinishedVolumeRestore names one volume whose safety copies may still be needed.
type UnfinishedVolumeRestore struct {
	App, VolumeName string
	// Waiting is true when a cut off restore waits for a decision, false when one only runs.
	Waiting bool
}

// ListUnfinishedVolumeRestores returns the volumes with a restore that runs, or that was cut off and waits for a decision.
func (db *DB) ListUnfinishedVolumeRestores(ctx context.Context) ([]UnfinishedVolumeRestore, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT w.service_name, w.volume_name, MAX(w.status = 'failed') FROM restore_history w JOIN desired_services s ON s.name = w.service_name
		WHERE w.resource_kind = 'volume' AND (w.status = 'running' OR (`+waitingRestoreRow+` AND s.suspended = 1 AND NOT `+ofOlderApp+`))
		GROUP BY w.service_name, w.volume_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list unfinished volume restores: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []UnfinishedVolumeRestore
	for rows.Next() {
		var u UnfinishedVolumeRestore
		if err := rows.Scan(&u.App, &u.VolumeName, &u.Waiting); err != nil {
			return nil, fmt.Errorf("store: scan unfinished volume restore: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// HasUndecidedRestore reports whether a cut off volume restore of name still waits for a decision.
func (db *DB) HasUndecidedRestore(ctx context.Context, name string) (bool, error) {
	var open bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM restore_history w WHERE w.service_name = ? AND `+undecidedRestore+`)`, name).Scan(&open); err != nil {
		return false, fmt.Errorf("store: read undecided restores of %q: %w", name, err)
	}
	return open, nil
}

// KeepUndecidedRestores dates an app brought back by undo before its waiting restores. Its new row would
// otherwise make them look like work of an older app of the same name.
func (db *DB) KeepUndecidedRestores(ctx context.Context, name string) error {
	const first = `(SELECT MIN(w.started_at) FROM restore_history w WHERE w.service_name = ? AND ` + waitingRestoreRow + `)`
	if _, err := db.ExecContext(ctx, `UPDATE apps SET created_at = `+first+` WHERE name = ? AND created_at > `+first, name, name, name); err != nil {
		return fmt.Errorf("store: keep undecided restores of %q: %w", name, err)
	}
	return nil
}
