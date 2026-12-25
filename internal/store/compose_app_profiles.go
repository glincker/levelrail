package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// GetComposeAppProfiles returns the profiles repository deploys of appID enable, nil when none were chosen.
func (db *DB) GetComposeAppProfiles(ctx context.Context, appID string) ([]string, error) {
	// ref: e49ef6720e28
	var raw string
	err := db.QueryRowContext(ctx, `SELECT profiles FROM compose_app_profiles WHERE app_id = ?`, appID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get compose profiles for %q: %w", appID, err)
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("store: read compose profiles for %q: %w", appID, err)
	}
	return out, nil
}

// SetComposeAppProfiles replaces the chosen profiles and records who did it. An empty list keeps its row, so
// turning profiles off has an author too. Saving the same list again keeps the earlier author.
func (db *DB) SetComposeAppProfiles(ctx context.Context, appID string, profiles []string, changedBy string) error {
	raw, err := json.Marshal(nonNilSlice(profiles))
	if err != nil {
		return fmt.Errorf("store: marshal compose profiles for %q: %w", appID, err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO compose_app_profiles (app_id, profiles, updated_by_user_id, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(app_id) DO UPDATE SET
			updated_by_user_id = CASE WHEN compose_app_profiles.profiles = excluded.profiles
				THEN compose_app_profiles.updated_by_user_id ELSE excluded.updated_by_user_id END,
			profiles = excluded.profiles, updated_at = excluded.updated_at
	`, appID, string(raw), changedBy, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("store: set compose profiles for %q: %w", appID, err)
	}
	return nil
}

// SetComposeAppPathChanger records who last changed the compose file repository deploys of appID read.
func (db *DB) SetComposeAppPathChanger(ctx context.Context, appID, changedBy string) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO compose_app_path_changes (app_id, updated_by_user_id, updated_at)
		SELECT id, ?, ? FROM apps WHERE id = ?
		ON CONFLICT(app_id) DO UPDATE SET updated_by_user_id = excluded.updated_by_user_id, updated_at = excluded.updated_at
	`, changedBy, time.Now().UTC().Format(time.RFC3339Nano), appID); err != nil {
		return fmt.Errorf("store: set compose path changer for %q: %w", appID, err)
	}
	return nil
}

// ComposeAppChangers returns who last changed appID's profiles and its compose file, empty when nobody did.
func (db *DB) ComposeAppChangers(ctx context.Context, appID string) (profilesBy, pathBy string, err error) {
	err = db.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT updated_by_user_id FROM compose_app_profiles WHERE app_id = ?), ''),
		COALESCE((SELECT updated_by_user_id FROM compose_app_path_changes WHERE app_id = ?), '')
	`, appID, appID).Scan(&profilesBy, &pathBy)
	if err != nil {
		return "", "", fmt.Errorf("store: get compose changers for %q: %w", appID, err)
	}
	return profilesBy, pathBy, nil
}
