package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// PatchWindow is when one server installs security updates on its own.
type PatchWindow struct {
	NodeID     string
	Weekdays   []time.Weekday
	StartHour  int
	Hours      int
	Timezone   string
	Reboot     bool
	LastWindow string
	LastStatus string
	LastDetail string
	LastRunAt  time.Time
}

const patchWindowColumns = `node_id, weekdays, start_hour, hours, timezone, reboot, last_window, last_status, last_detail, last_run_at`

func scanPatchWindow(row interface{ Scan(...any) error }) (PatchWindow, error) {
	// ref: 20ec351bb70e
	var w PatchWindow
	var days, ran string
	if err := row.Scan(&w.NodeID, &days, &w.StartHour, &w.Hours, &w.Timezone, &w.Reboot, &w.LastWindow, &w.LastStatus, &w.LastDetail, &ran); err != nil {
		return w, err
	}
	for d := range strings.SplitSeq(days, ",") {
		if n, err := strconv.Atoi(d); err == nil {
			w.Weekdays = append(w.Weekdays, time.Weekday(n))
		}
	}
	w.LastRunAt, _ = time.Parse(time.RFC3339, ran)
	return w, nil
}

// GetPatchWindow returns found=false when the server has no window.
func (db *DB) GetPatchWindow(ctx context.Context, nodeID string) (PatchWindow, bool, error) {
	w, err := scanPatchWindow(db.QueryRowContext(ctx, `SELECT `+patchWindowColumns+` FROM patch_windows WHERE node_id = ?`, nodeID))
	if errors.Is(err, sql.ErrNoRows) {
		return PatchWindow{}, false, nil
	}
	if err != nil {
		return PatchWindow{}, false, fmt.Errorf("store: get patch window: %w", err)
	}
	return w, true, nil
}

// SavePatchWindow creates or replaces a server's window, keeping its last run.
func (db *DB) SavePatchWindow(ctx context.Context, w PatchWindow) error {
	days := make([]string, len(w.Weekdays))
	for i, d := range w.Weekdays {
		days[i] = strconv.Itoa(int(d))
	}
	_, err := db.ExecContext(ctx, `INSERT INTO patch_windows (node_id, weekdays, start_hour, hours, timezone, reboot) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET weekdays = excluded.weekdays, start_hour = excluded.start_hour, hours = excluded.hours,
		timezone = excluded.timezone, reboot = excluded.reboot`,
		w.NodeID, strings.Join(days, ","), w.StartHour, w.Hours, w.Timezone, w.Reboot)
	if err != nil {
		return fmt.Errorf("store: save patch window: %w", err)
	}
	return nil
}

// RecordPatchWindowRun stores how the window keyed by w.LastWindow went.
func (db *DB) RecordPatchWindowRun(ctx context.Context, w PatchWindow) error {
	_, err := db.ExecContext(ctx, `UPDATE patch_windows SET last_window = ?, last_status = ?, last_detail = ?, last_run_at = ? WHERE node_id = ?`,
		w.LastWindow, w.LastStatus, w.LastDetail, w.LastRunAt.UTC().Format(time.RFC3339), w.NodeID)
	if err != nil {
		return fmt.Errorf("store: record patch window run: %w", err)
	}
	return nil
}

// DeletePatchWindow turns a server's window off.
func (db *DB) DeletePatchWindow(ctx context.Context, nodeID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM patch_windows WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("store: delete patch window: %w", err)
	}
	return nil
}

// ListPatchWindows returns every window.
func (db *DB) ListPatchWindows(ctx context.Context) ([]PatchWindow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+patchWindowColumns+` FROM patch_windows ORDER BY node_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list patch windows: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PatchWindow
	for rows.Next() {
		w, err := scanPatchWindow(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan patch window: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
