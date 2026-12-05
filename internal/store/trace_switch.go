package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// TraceSwitch records what turning tracing on added to an app. Sums are
// SHA-256 of the written values, so a later user change is never removed.
type TraceSwitch struct {
	AppName   string            `json:"-"`
	Env       map[string]string `json:"env,omitempty"`
	HeaderSum string            `json:"header_sum,omitempty"`
	// KeySum is set only when the switch created the ingest key.
	KeySum    string    `json:"key_sum,omitempty"`
	Runtime   string    `json:"runtime,omitempty"`
	Endpoint  string    `json:"endpoint,omitempty"`
	EnabledAt time.Time `json:"-"`
}

// GetTraceSwitch returns the app's switch record, or nil when it is off.
func (db *DB) GetTraceSwitch(ctx context.Context, app string) (*TraceSwitch, error) {
	// ref: 6e81c3a423c6
	var raw, at string
	err := db.QueryRowContext(ctx, `SELECT state, enabled_at FROM app_trace_switch WHERE app_name = ?`, app).Scan(&raw, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get trace switch %q: %w", app, err)
	}
	s := &TraceSwitch{}
	if err := json.Unmarshal([]byte(raw), s); err != nil {
		return nil, fmt.Errorf("store: decode trace switch %q: %w", app, err)
	}
	s.AppName = app
	if s.EnabledAt, err = time.Parse(time.RFC3339Nano, at); err != nil {
		return nil, fmt.Errorf("store: trace switch %q: enabled_at: %w", app, err)
	}
	return s, nil
}

// SaveTraceSwitch creates or replaces the app's switch record.
func (db *DB) SaveTraceSwitch(ctx context.Context, s TraceSwitch) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("store: encode trace switch %q: %w", s.AppName, err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO app_trace_switch (app_name, state, enabled_at) VALUES (?, ?, ?)
		ON CONFLICT (app_name) DO UPDATE SET state = excluded.state, enabled_at = excluded.enabled_at`,
		s.AppName, string(raw), s.EnabledAt.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("store: save trace switch %q: %w", s.AppName, err)
	}
	return nil
}

// DeleteTraceSwitch removes the app's switch record, if any.
func (db *DB) DeleteTraceSwitch(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_trace_switch WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete trace switch %q: %w", app, err)
	}
	return nil
}
