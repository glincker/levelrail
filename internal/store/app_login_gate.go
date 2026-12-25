package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Who may pass an app's login gate.
const (
	LoginGateAllowAppViewers = "app_viewers"
	LoginGateAllowAdmins     = "admins"
)

// AppLoginGate puts the built-in sign-in in front of every domain of an app.
type AppLoginGate struct {
	App     string
	Enabled bool
	Allow   string
	// SetupHold marks a gate an install put there until the app's own setup is done.
	SetupHold bool
	UpdatedAt time.Time
}

// GetAppLoginGate returns the app's own row, if it has one.
func (db *DB) GetAppLoginGate(ctx context.Context, app string) (AppLoginGate, bool, error) {
	// ref: 6d5920da0ea5
	g := AppLoginGate{App: app}
	var at string
	err := db.QueryRowContext(ctx, `SELECT enabled, allow_preset, setup_hold, updated_at FROM app_login_gate WHERE app = ?`, app).Scan(&g.Enabled, &g.Allow, &g.SetupHold, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return AppLoginGate{}, false, nil
	}
	if err != nil {
		return AppLoginGate{}, false, fmt.Errorf("store: get login gate of %q: %w", app, err)
	}
	g.UpdatedAt, _ = time.Parse(time.RFC3339Nano, at)
	return g, true, nil
}

// SetAppLoginGate saves the app's row. A caller that leaves SetupHold out takes the gate over from an install.
func (db *DB) SetAppLoginGate(ctx context.Context, g AppLoginGate) error {
	if g.Allow != LoginGateAllowAppViewers && g.Allow != LoginGateAllowAdmins {
		return fmt.Errorf("store: login gate preset %q is not known", g.Allow)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO app_login_gate (app, enabled, allow_preset, setup_hold, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (app) DO UPDATE SET enabled = excluded.enabled, allow_preset = excluded.allow_preset, setup_hold = excluded.setup_hold, updated_at = excluded.updated_at`,
		g.App, g.Enabled, g.Allow, g.SetupHold, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: set login gate of %q: %w", g.App, err)
	}
	return nil
}

// HoldAppForSetup gates app until its setup is done. An existing row wins, so an
// administrator's own choice is never replaced; held reports whether this call wrote it.
func (db *DB) HoldAppForSetup(ctx context.Context, app string) (held bool, err error) {
	res, err := db.ExecContext(ctx, `INSERT INTO app_login_gate (app, enabled, allow_preset, setup_hold, updated_at) VALUES (?, 1, ?, 1, ?)
		ON CONFLICT (app) DO NOTHING`, app, LoginGateAllowAppViewers, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, fmt.Errorf("store: hold %q for setup: %w", app, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ReleaseSetupHold removes a gate an install put there. It never touches a gate an
// administrator set: released is false then, and also when there is no hold.
func (db *DB) ReleaseSetupHold(ctx context.Context, app string) (released bool, err error) {
	res, err := db.ExecContext(ctx, `DELETE FROM app_login_gate WHERE app = ? AND enabled = 1 AND setup_hold = 1`, app)
	if err != nil {
		return false, fmt.Errorf("store: release setup hold of %q: %w", app, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListLoginGatedApps maps every gated app name to its gate. Previews and
// branch deploys inherit their parent's gate; App keeps the child's name.
func (db *DB) ListLoginGatedApps(ctx context.Context) (map[string]AppLoginGate, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT app, allow_preset, 1 FROM app_login_gate WHERE enabled = 1
		UNION ALL
		SELECT p.preview_app_id, g.allow_preset, 0 FROM preview_environments p JOIN app_login_gate g ON g.app = p.app_name AND g.enabled = 1
		UNION ALL
		SELECT b.deploy_app_id, g.allow_preset, 0 FROM branch_deploys b JOIN app_login_gate g ON g.app = b.app_name AND g.enabled = 1`)
	if err != nil {
		return nil, fmt.Errorf("store: list login gated apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]AppLoginGate{}
	for rows.Next() {
		g := AppLoginGate{Enabled: true}
		var own bool
		if err := rows.Scan(&g.App, &g.Allow, &own); err != nil {
			return nil, fmt.Errorf("store: scan login gated app: %w", err)
		}
		// The stricter preset wins when an app is gated twice.
		if prev, ok := out[g.App]; !ok || prev.Allow != LoginGateAllowAdmins {
			out[g.App] = g
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate login gated apps: %w", err)
	}
	if err := db.addCandidateGates(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// addCandidateGates gates every deploy candidate from its row alone, so none is ever public.
// App names the live app: whoever may open that one may try the new version.
func (db *DB) addCandidateGates(ctx context.Context, out map[string]AppLoginGate) error {
	rows, err := db.QueryContext(ctx, `SELECT service_name, app_name FROM deploy_candidates`)
	if err != nil {
		return fmt.Errorf("store: list deploy candidate gates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var service, app string
		if err := rows.Scan(&service, &app); err != nil {
			return fmt.Errorf("store: scan deploy candidate gate: %w", err)
		}
		allow := LoginGateAllowAppViewers
		if out[app].Allow == LoginGateAllowAdmins || out[service].Allow == LoginGateAllowAdmins {
			allow = LoginGateAllowAdmins
		}
		out[service] = AppLoginGate{App: app, Enabled: true, Allow: allow}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate deploy candidate gates: %w", err)
	}
	return nil
}

// AppRoutedDomains is the host set the ingress routes for app: its active
// environment's own set when it has one, else its default domains.
func (db *DB) AppRoutedDomains(ctx context.Context, app string) ([]string, error) {
	svc, err := db.GetDesiredService(ctx, app)
	if err != nil {
		return nil, err
	}
	sets, err := db.ListAllServiceEnvironmentDomains(ctx)
	if err != nil {
		return nil, err
	}
	return EffectiveServiceDomains(svc.Domains, svc.EnvironmentID, sets[app]), nil
}

// LoginGateForDomain returns the gate of the app that serves domain.
func (db *DB) LoginGateForDomain(ctx context.Context, domain string) (AppLoginGate, bool, error) {
	gated, err := db.ListLoginGatedApps(ctx)
	if err != nil || len(gated) == 0 {
		return AppLoginGate{}, false, err
	}
	owner, found, err := db.DomainAppOwnerOf(ctx, domain)
	if err != nil {
		return AppLoginGate{}, false, err
	}
	if found {
		g, ok := gated[owner]
		return g, ok, nil
	}
	// A static site on trial has no service, so its row alone names the host.
	var copyName string
	switch err := db.QueryRowContext(ctx, `SELECT service_name FROM deploy_candidates WHERE host = ?`, domain).Scan(&copyName); {
	case err == nil:
		g, ok := gated[copyName]
		return g, ok, nil
	case !errors.Is(err, sql.ErrNoRows):
		return AppLoginGate{}, false, fmt.Errorf("store: find the version on trial at %q: %w", domain, err)
	}
	// Environment domain sets are not in service_domains.
	for app, g := range gated {
		domains, err := db.AppRoutedDomains(ctx, app)
		if errors.Is(err, ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return AppLoginGate{}, false, err
		}
		if slices.Contains(domains, domain) {
			return g, true, nil
		}
	}
	return AppLoginGate{}, false, nil
}
