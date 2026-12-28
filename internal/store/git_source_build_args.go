package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// loadBuildInputs fills the build arguments and secret names of a connected repository.
func (db *DB) loadBuildInputs(ctx context.Context, g *GitSource) error {
	// ref: 9d90b6c26268
	var args, secrets string
	err := db.reader().QueryRowContext(ctx, `SELECT args, secrets FROM git_source_build_inputs WHERE service_name = ?`, g.ServiceName).Scan(&args, &secrets)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: build inputs of %q: %w", g.ServiceName, err)
	}
	if err := json.Unmarshal([]byte(args), &g.BuildArgs); err != nil {
		return fmt.Errorf("store: build inputs of %q: decode args: %w", g.ServiceName, err)
	}
	if err := json.Unmarshal([]byte(secrets), &g.BuildSecrets); err != nil {
		return fmt.Errorf("store: build inputs of %q: decode secrets: %w", g.ServiceName, err)
	}
	return nil
}

// SetGitSourceBuildInputs replaces the build arguments and secret names of a connected repository.
func (db *DB) SetGitSourceBuildInputs(ctx context.Context, service string, args map[string]string, secrets []string) error {
	if args == nil {
		args = map[string]string{}
	}
	if secrets == nil {
		secrets = []string{}
	}
	a, err := json.Marshal(args)
	if err != nil {
		return fmt.Errorf("store: build inputs of %q: encode args: %w", service, err)
	}
	s, err := json.Marshal(secrets)
	if err != nil {
		return fmt.Errorf("store: build inputs of %q: encode secrets: %w", service, err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO git_source_build_inputs (service_name, args, secrets) VALUES (?, ?, ?)
		ON CONFLICT(service_name) DO UPDATE SET args = excluded.args, secrets = excluded.secrets`, service, string(a), string(s))
	if err != nil {
		return fmt.Errorf("store: save build inputs of %q: %w", service, err)
	}
	return nil
}
