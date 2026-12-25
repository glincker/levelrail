package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// AppBuildSettings is one app's persistent build options
// (migrations/3229_app_build_settings.sql).
type AppBuildSettings struct {
	AppName   string
	Target    string
	NoCache   bool
	Provider  string
	UpdatedAt string
	// DockerfileOverride replaces the repo Dockerfile at build time when set.
	DockerfileOverride string
	// Patches are unified diffs applied in order to the checkout before the build.
	Patches []BuildPatch
	// Platforms are the os/arch values one image is built for; empty builds for the app's server only.
	Platforms []string
}

// BuildPatch is one named unified diff.
type BuildPatch struct {
	Name string `json:"name"`
	Diff string `json:"diff"`
}

// GetAppBuildSettings returns the app's settings; a missing row is the zero value with found false.
func (db *DB) GetAppBuildSettings(ctx context.Context, appName string) (AppBuildSettings, bool, error) {
	s := AppBuildSettings{AppName: appName}
	var noCache int
	var patches, platforms string
	err := db.QueryRowContext(ctx, `SELECT target, no_cache, provider, updated_at, dockerfile_override, patches, platforms FROM app_build_settings WHERE app_name = ?`, appName).
		Scan(&s.Target, &noCache, &s.Provider, &s.UpdatedAt, &s.DockerfileOverride, &patches, &platforms)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, nil
	}
	if err != nil {
		return s, false, fmt.Errorf("store: get build settings for %q: %w", appName, err)
	}
	s.NoCache = noCache != 0
	if err := json.Unmarshal([]byte(patches), &s.Patches); err != nil {
		return s, false, fmt.Errorf("store: decode build patches for %q: %w", appName, err)
	}
	if err := json.Unmarshal([]byte(platforms), &s.Platforms); err != nil {
		return s, false, fmt.Errorf("store: decode build platforms for %q: %w", appName, err)
	}
	return s, true, nil
}

// SaveAppBuildSettings upserts the app's settings.
func (db *DB) SaveAppBuildSettings(ctx context.Context, s AppBuildSettings) error {
	if s.UpdatedAt == "" {
		s.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	noCache := 0
	if s.NoCache {
		noCache = 1
	}
	patches, err := json.Marshal(append([]BuildPatch{}, s.Patches...))
	if err != nil {
		return fmt.Errorf("store: encode build patches for %q: %w", s.AppName, err)
	}
	platforms, err := json.Marshal(append([]string{}, s.Platforms...))
	if err != nil {
		return fmt.Errorf("store: encode build platforms for %q: %w", s.AppName, err)
	}
	// The EXISTS guard keeps a save racing an app delete from leaving an orphan row.
	res, err := db.ExecContext(ctx, `
		INSERT INTO app_build_settings (app_name, target, no_cache, provider, updated_at, dockerfile_override, patches, platforms)
		SELECT ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM desired_services WHERE name = ?)
		ON CONFLICT(app_name) DO UPDATE SET target = excluded.target, no_cache = excluded.no_cache,
			provider = excluded.provider, updated_at = excluded.updated_at,
			dockerfile_override = excluded.dockerfile_override, patches = excluded.patches, platforms = excluded.platforms
	`, s.AppName, s.Target, noCache, s.Provider, s.UpdatedAt, s.DockerfileOverride, string(patches), string(platforms), s.AppName)
	if err != nil {
		return fmt.Errorf("store: save build settings for %q: %w", s.AppName, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrServiceNotFound
	}
	return nil
}
