package store

import "context"

// ReleaseInfo names the deploy and commit behind an image an app runs. A field
// is empty when history does not know it.
type ReleaseInfo struct {
	DeployID string
	Commit   string
	Branch   string
}

// GetReleaseInfo returns what put image live for serviceName. A restart, start or
// stop ships nothing, so it keeps the id of the deploy it re-ran. A rollback has its
// own id but no commit, so the commit comes from the build that produced the image.
func (db *DB) GetReleaseInfo(ctx context.Context, serviceName, image string) (ReleaseInfo, error) {
	// ref: d45b765000a2
	const from = ` FROM deploy_attempts WHERE service_name = ? AND image = ? AND (status IN (?, ?, ?) OR (status = ? AND rollout_state = ?))`
	args := []any{serviceName, image, DeployAttemptStatusRunning, DeployAttemptStatusSucceeded, DeployAttemptStatusPending,
		DeployAttemptStatusFailed, RolloutStateFailed}

	shipped, err := db.queryLightAttempts(ctx, "release of "+serviceName,
		`SELECT `+deployAttemptLightColumns+from+` AND source NOT IN (?, ?, ?) ORDER BY started_at DESC, id DESC LIMIT 1`,
		append(args[:len(args):len(args)], DeployAttemptSourceRestart, DeployAttemptSourceStart, DeployAttemptSourceStop)...)
	if err != nil || len(shipped) == 0 {
		return ReleaseInfo{}, err
	}
	// An upload stores a content label in commit_sha, not a git commit.
	built, err := db.queryLightAttempts(ctx, "commit of "+serviceName,
		`SELECT `+deployAttemptLightColumns+from+` AND commit_sha <> '' AND source <> ? ORDER BY started_at DESC, id DESC LIMIT 1`,
		append(args[:len(args):len(args)], DeployAttemptSourceUpload)...)
	if err != nil {
		return ReleaseInfo{}, err
	}
	info := ReleaseInfo{DeployID: shipped[0].ID}
	if len(built) > 0 {
		info.Commit, info.Branch = built[0].CommitSHA, built[0].Branch
	}
	return info, nil
}
