package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrOnCallNotFound is returned when no schedule or override has the given id.
var ErrOnCallNotFound = errors.New("store: on-call schedule not found")

// OnCallMember is one person in a rotation; ChannelID is the notification channel that reaches them.
type OnCallMember struct {
	UserID    string `json:"user_id"`
	ChannelID string `json:"channel_id,omitempty"`
}

// OnCallOverride puts one person on call for a time range.
type OnCallOverride struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	ChannelID string    `json:"channel_id,omitempty"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	CreatedBy string    `json:"created_by,omitempty"`
}

// OnCallStep notifies a target once an alert has fired unacknowledged for AfterMinutes.
type OnCallStep struct {
	AfterMinutes int    `json:"after_minutes"`
	Target       string `json:"target"`
	ChannelID    string `json:"channel_id,omitempty"`
}

// OnCallSchedule is a rotation plus its escalation steps; internal/oncall holds the logic over it.
type OnCallSchedule struct {
	ID               string           `json:"id"`
	Name             string           `json:"name"`
	Timezone         string           `json:"timezone"`
	Handoff          string           `json:"handoff"`
	HandoffWeekday   int              `json:"handoff_weekday"`
	HandoffTime      string           `json:"handoff_time"`
	StartDate        string           `json:"start_date"`
	App              string           `json:"app,omitempty"`
	DefaultChannelID string           `json:"default_channel_id,omitempty"`
	Members          []OnCallMember   `json:"members"`
	Overrides        []OnCallOverride `json:"overrides"`
	Steps            []OnCallStep     `json:"steps"`
	Enabled          bool             `json:"enabled"`
	CreatedBy        string           `json:"created_by,omitempty"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

const oncallColumns = `id, name, timezone, handoff, handoff_weekday, handoff_time, start_date, app, default_channel_id, steps, enabled, created_by, created_at, updated_at`

func scanOnCall(scan func(...any) error) (OnCallSchedule, error) {
	// ref: b315ecbd1450
	var s OnCallSchedule
	var steps, created, updated string
	if err := scan(&s.ID, &s.Name, &s.Timezone, &s.Handoff, &s.HandoffWeekday, &s.HandoffTime, &s.StartDate, &s.App,
		&s.DefaultChannelID, &steps, &s.Enabled, &s.CreatedBy, &created, &updated); err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(steps), &s.Steps); err != nil {
		return s, fmt.Errorf("store: on-call %q steps: %w", s.ID, err)
	}
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	s.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	s.Members, s.Overrides = []OnCallMember{}, []OnCallOverride{}
	return s, nil
}

func (db *DB) loadOnCallChildren(ctx context.Context, list []OnCallSchedule) error {
	idx := map[string]int{}
	for i := range list {
		idx[list[i].ID] = i
	}
	mrows, err := db.QueryContext(ctx, `SELECT schedule_id, user_id, channel_id FROM oncall_members ORDER BY schedule_id, position`)
	if err != nil {
		return fmt.Errorf("store: list on-call members: %w", err)
	}
	defer func() { _ = mrows.Close() }()
	for mrows.Next() {
		var sid string
		var m OnCallMember
		if err := mrows.Scan(&sid, &m.UserID, &m.ChannelID); err != nil {
			return err
		}
		if i, ok := idx[sid]; ok {
			list[i].Members = append(list[i].Members, m)
		}
	}
	if err := mrows.Err(); err != nil {
		return err
	}
	orows, err := db.QueryContext(ctx, `SELECT id, schedule_id, user_id, channel_id, starts_at, ends_at, created_by FROM oncall_overrides ORDER BY starts_at`)
	if err != nil {
		return fmt.Errorf("store: list on-call overrides: %w", err)
	}
	defer func() { _ = orows.Close() }()
	for orows.Next() {
		var sid, starts, ends string
		var o OnCallOverride
		if err := orows.Scan(&o.ID, &sid, &o.UserID, &o.ChannelID, &starts, &ends, &o.CreatedBy); err != nil {
			return err
		}
		o.StartsAt, _ = time.Parse(time.RFC3339Nano, starts)
		o.EndsAt, _ = time.Parse(time.RFC3339Nano, ends)
		if i, ok := idx[sid]; ok {
			list[i].Overrides = append(list[i].Overrides, o)
		}
	}
	return orows.Err()
}

// ListOnCallSchedules returns every schedule with its members and overrides, by name.
func (db *DB) ListOnCallSchedules(ctx context.Context) ([]OnCallSchedule, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+oncallColumns+` FROM oncall_schedules ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list on-call schedules: %w", err)
	}
	var out []OnCallSchedule
	for rows.Next() {
		s, err := scanOnCall(rows.Scan)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	if err := db.loadOnCallChildren(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetOnCallSchedule returns one schedule or ErrOnCallNotFound.
func (db *DB) GetOnCallSchedule(ctx context.Context, id string) (*OnCallSchedule, error) {
	s, err := scanOnCall(db.QueryRowContext(ctx, `SELECT `+oncallColumns+` FROM oncall_schedules WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOnCallNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get on-call schedule %q: %w", id, err)
	}
	one := []OnCallSchedule{s}
	if err := db.loadOnCallChildren(ctx, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// SaveOnCallSchedule creates or replaces a schedule and its members. Overrides are managed separately.
func (db *DB) SaveOnCallSchedule(ctx context.Context, s OnCallSchedule) error {
	steps, err := json.Marshal(s.Steps)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now().UTC()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save on-call schedule: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO oncall_schedules (`+oncallColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, timezone = excluded.timezone, handoff = excluded.handoff,
			handoff_weekday = excluded.handoff_weekday, handoff_time = excluded.handoff_time, start_date = excluded.start_date,
			app = excluded.app, default_channel_id = excluded.default_channel_id, steps = excluded.steps,
			enabled = excluded.enabled, updated_at = excluded.updated_at`,
		s.ID, s.Name, s.Timezone, s.Handoff, s.HandoffWeekday, s.HandoffTime, s.StartDate, s.App, s.DefaultChannelID,
		string(steps), s.Enabled, s.CreatedBy, s.CreatedAt.UTC().Format(time.RFC3339Nano), now); err != nil {
		return fmt.Errorf("store: save on-call schedule %q: %w", s.ID, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM oncall_members WHERE schedule_id = ?`, s.ID); err != nil {
		return err
	}
	for i, m := range s.Members {
		if _, err := tx.ExecContext(ctx, `INSERT INTO oncall_members (schedule_id, position, user_id, channel_id) VALUES (?, ?, ?, ?)`,
			s.ID, i, m.UserID, m.ChannelID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteOnCallSchedule removes a schedule; its members, overrides and escalation marks go with it.
func (db *DB) DeleteOnCallSchedule(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM oncall_schedules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete on-call schedule %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrOnCallNotFound
	}
	return nil
}

// AddOnCallOverride stores an override on a schedule.
func (db *DB) AddOnCallOverride(ctx context.Context, scheduleID string, o OnCallOverride) error {
	if _, err := db.GetOnCallSchedule(ctx, scheduleID); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO oncall_overrides (id, schedule_id, user_id, channel_id, starts_at, ends_at, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, o.ID, scheduleID, o.UserID, o.ChannelID,
		o.StartsAt.UTC().Format(time.RFC3339Nano), o.EndsAt.UTC().Format(time.RFC3339Nano), o.CreatedBy, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: add on-call override: %w", err)
	}
	return nil
}

// DeleteOnCallOverride removes one override of a schedule.
func (db *DB) DeleteOnCallOverride(ctx context.Context, scheduleID, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM oncall_overrides WHERE schedule_id = ? AND id = ?`, scheduleID, id)
	if err != nil {
		return fmt.Errorf("store: delete on-call override: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrOnCallNotFound
	}
	return nil
}

// StepSent reports whether an escalation step was already sent for one firing episode.
func (db *DB) StepSent(ctx context.Context, scheduleID, ruleID string, since time.Time, step int) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM oncall_escalations WHERE schedule_id = ? AND rule_id = ? AND since = ? AND step = ?`,
		scheduleID, ruleID, since.UTC().Format(time.RFC3339Nano), step).Scan(&n)
	return n > 0, err
}

// MarkStepSent records a sent step and drops marks of earlier episodes of the same rule.
func (db *DB) MarkStepSent(ctx context.Context, scheduleID, ruleID string, since time.Time, step int, at time.Time) error {
	s := since.UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx, `DELETE FROM oncall_escalations WHERE schedule_id = ? AND rule_id = ? AND since < ?`, scheduleID, ruleID, s); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO oncall_escalations (schedule_id, rule_id, since, step, sent_at) VALUES (?, ?, ?, ?, ?)`,
		scheduleID, ruleID, s, step, at.UTC().Format(time.RFC3339Nano))
	return err
}
