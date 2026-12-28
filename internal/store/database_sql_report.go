package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrSQLReportNotFound means the schedule has no delivery.
var ErrSQLReportNotFound = errors.New("store: sql report not found")

// DatabaseSQLReport is where one schedule's result is sent.
type DatabaseSQLReport struct {
	ScheduleID  string
	ChannelID   string
	When        string
	Format      string
	MatchColumn string
	MatchOp     string
	MatchValue  string
	Fingerprint string
	LastStatus  string
	LastAt      string
}

// SaveDatabaseSQLReport creates or replaces a schedule's delivery.
func (db *DB) SaveDatabaseSQLReport(ctx context.Context, r DatabaseSQLReport) error {
	// ref: e99433d15c06
	_, err := db.ExecContext(ctx, `
		INSERT INTO database_sql_reports (schedule_id, channel_id, send_when, format, match_column, match_op, match_value, fingerprint)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(schedule_id) DO UPDATE SET channel_id = excluded.channel_id, send_when = excluded.send_when, format = excluded.format,
			match_column = excluded.match_column, match_op = excluded.match_op, match_value = excluded.match_value,
			fingerprint = excluded.fingerprint, last_status = '', last_at = ''
	`, r.ScheduleID, r.ChannelID, r.When, r.Format, r.MatchColumn, r.MatchOp, r.MatchValue, r.Fingerprint)
	if err != nil {
		return fmt.Errorf("store: save sql report: %w", err)
	}
	return nil
}

// GetDatabaseSQLReport returns the delivery or ErrSQLReportNotFound.
func (db *DB) GetDatabaseSQLReport(ctx context.Context, scheduleID string) (DatabaseSQLReport, error) {
	var r DatabaseSQLReport
	err := db.QueryRowContext(ctx, `SELECT schedule_id, channel_id, send_when, format, match_column, match_op, match_value, fingerprint, last_status, last_at
		FROM database_sql_reports WHERE schedule_id = ?`, scheduleID).Scan(&r.ScheduleID, &r.ChannelID, &r.When, &r.Format,
		&r.MatchColumn, &r.MatchOp, &r.MatchValue, &r.Fingerprint, &r.LastStatus, &r.LastAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrSQLReportNotFound
	}
	if err != nil {
		return r, fmt.Errorf("store: get sql report: %w", err)
	}
	return r, nil
}

// SetDatabaseSQLReportStatus records what happened to the last delivery.
func (db *DB) SetDatabaseSQLReportStatus(ctx context.Context, scheduleID, status string) error {
	if _, err := db.ExecContext(ctx, `UPDATE database_sql_reports SET last_status = ?, last_at = ? WHERE schedule_id = ?`, status, nowRFC3339(), scheduleID); err != nil {
		return fmt.Errorf("store: set sql report status: %w", err)
	}
	return nil
}

// DeleteDatabaseSQLReport removes the delivery.
func (db *DB) DeleteDatabaseSQLReport(ctx context.Context, scheduleID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM database_sql_reports WHERE schedule_id = ?`, scheduleID); err != nil {
		return fmt.Errorf("store: delete sql report: %w", err)
	}
	return nil
}
