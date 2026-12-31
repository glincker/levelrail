package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ListFailedDeployAttempts returns the newest failed deploys of the named apps started at or after
// since, without snapshots, at most limit rows, and whether more exist. Restarts, starts and stops
// ship nothing and are left out.
func (db *DB) ListFailedDeployAttempts(ctx context.Context, apps []string, since time.Time, limit int) ([]DeployAttempt, bool, error) {
	if len(apps) == 0 || limit <= 0 {
		return nil, false, nil
	}
	names, err := json.Marshal(apps)
	if err != nil {
		return nil, false, fmt.Errorf("store: marshal failed attempt apps: %w", err)
	}
	out, err := db.queryLightAttempts(ctx, "list failed deploy attempts", `
		SELECT `+deployAttemptLightColumns+` FROM deploy_attempts
		WHERE service_name IN (SELECT value FROM json_each(?))
			AND started_at >= ? AND status = ? AND source NOT IN (?, ?, ?)
		ORDER BY started_at DESC, id DESC
		LIMIT ?`, string(names), since.UTC().Format(time.RFC3339), DeployAttemptStatusFailed,
		DeployAttemptSourceRestart, DeployAttemptSourceStart, DeployAttemptSourceStop, limit+1)
	if err != nil {
		return nil, false, err
	}
	if len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}
