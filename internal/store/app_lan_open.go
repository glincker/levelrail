package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// AppLANOpen is one temporary LAN exposure (migrations/3390). Prev* is what closing restores.
type AppLANOpen struct {
	AppName       string
	Incarnation   string
	OpenedAt      string
	ExpiresAt     string
	OpenedBy      string
	BindAddress   string
	HostPort      int
	RuleID        string
	PrevBind      string
	PrevHostPort  int
	PrevPublished []PublishedPort
	// Unrestricted marks an opening with no subnet limit in front of it.
	Unrestricted bool
	Subnet       string
}

const appLANOpenColumns = `app_name, incarnation, opened_at, expires_at, opened_by, bind_address, host_port, rule_id, prev_bind_address, prev_host_port, prev_published, unrestricted, subnet`

func scanAppLANOpen(scan func(...any) error) (AppLANOpen, error) {
	// ref: dbcc88bbabd1
	var o AppLANOpen
	var published string
	if err := scan(&o.AppName, &o.Incarnation, &o.OpenedAt, &o.ExpiresAt, &o.OpenedBy, &o.BindAddress, &o.HostPort, &o.RuleID, &o.PrevBind, &o.PrevHostPort, &published, &o.Unrestricted, &o.Subnet); err != nil {
		return o, err
	}
	if err := json.Unmarshal([]byte(published), &o.PrevPublished); err != nil {
		return o, fmt.Errorf("store: decode lan open published ports: %w", err)
	}
	return o, nil
}

// GetAppLANOpen returns the open LAN exposure of app, or nil.
func (db *DB) GetAppLANOpen(ctx context.Context, app string) (*AppLANOpen, error) {
	o, err := scanAppLANOpen(db.QueryRowContext(ctx, `SELECT `+appLANOpenColumns+` FROM app_lan_open WHERE app_name = ?`, app).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get lan open for %q: %w", app, err)
	}
	return &o, nil
}

// InsertAppLANOpen records o; it fails when the app already has one, so the restore snapshot is never overwritten.
func (db *DB) InsertAppLANOpen(ctx context.Context, o AppLANOpen) error {
	published, err := json.Marshal(o.PrevPublished)
	if err != nil {
		return fmt.Errorf("store: encode lan open published ports: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO app_lan_open (`+appLANOpenColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.AppName, o.Incarnation, o.OpenedAt, o.ExpiresAt, o.OpenedBy, o.BindAddress, o.HostPort, o.RuleID, o.PrevBind, o.PrevHostPort, string(published), o.Unrestricted, o.Subnet); err != nil {
		return fmt.Errorf("store: save lan open for %q: %w", o.AppName, err)
	}
	return nil
}

// DeleteAppLANOpen forgets app's LAN exposure record.
func (db *DB) DeleteAppLANOpen(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_lan_open WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete lan open for %q: %w", app, err)
	}
	return nil
}

// ListAppLANOpens returns every record, soonest expiry first.
func (db *DB) ListAppLANOpens(ctx context.Context) ([]AppLANOpen, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+appLANOpenColumns+` FROM app_lan_open ORDER BY expires_at ASC, app_name ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list lan opens: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppLANOpen
	for rows.Next() {
		o, err := scanAppLANOpen(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan lan open: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
