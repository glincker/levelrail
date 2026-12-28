package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrAppCommandNotFound is returned when an app has no command of that name.
var ErrAppCommandNotFound = errors.New("store: app command not found")

// AppCommand is a named command an app's operators can run on demand.
type AppCommand struct {
	ID      string
	App     string
	Name    string
	Command string
	Confirm bool
	// RunAbility is the ability a caller needs on the app to run it.
	RunAbility string
	UpdatedAt  time.Time
}

// AppCommandRun is one finished run of a saved command.
type AppCommandRun struct {
	ID         string
	App        string
	Name       string
	Actor      string
	StartedAt  time.Time
	FinishedAt time.Time
	ExitCode   int
	Output     string
	Error      string
}

// SaveAppCommand creates a command or replaces the one with the same app and name.
func (db *DB) SaveAppCommand(ctx context.Context, c AppCommand) error {
	// ref: 0a3349411be1
	_, err := db.ExecContext(ctx, `
		INSERT INTO app_commands (id, app, name, command, confirm, run_ability, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (app, name) DO UPDATE SET command = excluded.command, confirm = excluded.confirm,
			run_ability = excluded.run_ability, updated_at = excluded.updated_at`,
		c.ID, c.App, c.Name, c.Command, c.Confirm, c.RunAbility, formatTime(c.UpdatedAt))
	if err != nil {
		return fmt.Errorf("store: save app command %q/%q: %w", c.App, c.Name, err)
	}
	return nil
}

const appCommandColumns = `id, app, name, command, confirm, run_ability, updated_at`

func scanAppCommand(row interface{ Scan(...any) error }) (AppCommand, error) {
	var c AppCommand
	var updated string
	if err := row.Scan(&c.ID, &c.App, &c.Name, &c.Command, &c.Confirm, &c.RunAbility, &updated); err != nil {
		return c, err
	}
	c.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return c, nil
}

// GetAppCommand returns one command.
func (db *DB) GetAppCommand(ctx context.Context, app, name string) (AppCommand, error) {
	c, err := scanAppCommand(db.QueryRowContext(ctx, `SELECT `+appCommandColumns+` FROM app_commands WHERE app = ? AND name = ?`, app, name))
	if errors.Is(err, sql.ErrNoRows) {
		return AppCommand{}, ErrAppCommandNotFound
	}
	if err != nil {
		return AppCommand{}, fmt.Errorf("store: get app command %q/%q: %w", app, name, err)
	}
	return c, nil
}

// ListAppCommands returns an app's commands by name.
func (db *DB) ListAppCommands(ctx context.Context, app string) ([]AppCommand, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+appCommandColumns+` FROM app_commands WHERE app = ? ORDER BY name`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list app commands %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppCommand
	for rows.Next() {
		c, err := scanAppCommand(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list app commands %q: %w", app, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list app commands %q: %w", app, err)
	}
	return out, nil
}

// DeleteAppCommand removes a command and its history.
func (db *DB) DeleteAppCommand(ctx context.Context, app, name string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM app_commands WHERE app = ? AND name = ?`, app, name)
	if err != nil {
		return fmt.Errorf("store: delete app command %q/%q: %w", app, name, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrAppCommandNotFound
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM app_command_runs WHERE app = ? AND name = ?`, app, name); err != nil {
		return fmt.Errorf("store: delete app command runs %q/%q: %w", app, name, err)
	}
	return nil
}

// SaveAppCommandRun records a run and keeps only the newest keep runs of that command.
func (db *DB) SaveAppCommandRun(ctx context.Context, r AppCommandRun, keep int) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO app_command_runs (id, app, name, actor, started_at, finished_at, exit_code, output, error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.App, r.Name, r.Actor, formatTime(r.StartedAt), formatTime(r.FinishedAt), r.ExitCode, r.Output, r.Error); err != nil {
		return fmt.Errorf("store: save app command run %q/%q: %w", r.App, r.Name, err)
	}
	if _, err := db.ExecContext(ctx, `
		DELETE FROM app_command_runs WHERE app = ? AND name = ? AND id NOT IN (
			SELECT id FROM app_command_runs WHERE app = ? AND name = ? ORDER BY started_at DESC LIMIT ?)`,
		r.App, r.Name, r.App, r.Name, keep); err != nil {
		return fmt.Errorf("store: prune app command runs %q/%q: %w", r.App, r.Name, err)
	}
	return nil
}

// ListAppCommandRuns returns a command's runs, newest first.
func (db *DB) ListAppCommandRuns(ctx context.Context, app, name string, limit int) ([]AppCommandRun, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, app, name, actor, started_at, finished_at, exit_code, output, error
		FROM app_command_runs WHERE app = ? AND name = ? ORDER BY started_at DESC LIMIT ?`, app, name, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list app command runs %q/%q: %w", app, name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppCommandRun
	for rows.Next() {
		var r AppCommandRun
		var started, finished string
		if err := rows.Scan(&r.ID, &r.App, &r.Name, &r.Actor, &started, &finished, &r.ExitCode, &r.Output, &r.Error); err != nil {
			return nil, fmt.Errorf("store: list app command runs %q/%q: %w", app, name, err)
		}
		r.StartedAt, _ = time.Parse(time.RFC3339Nano, started)
		r.FinishedAt, _ = time.Parse(time.RFC3339Nano, finished)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list app command runs %q/%q: %w", app, name, err)
	}
	return out, nil
}
