package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// How a deploy attempt's ImageDigest was obtained.
const (
	// DigestReasonResolved: the registry answered for the tag at deploy time.
	DigestReasonResolved = "Resolved"
	// DigestReasonPinned: the requested reference already carried a digest.
	DigestReasonPinned = "AlreadyPinned"
	// DigestReasonLocalBuild: the image ID of the image this deploy built.
	DigestReasonLocalBuild = "LocalBuild"
	// DigestReasonPullFailedUsingCached: the registry could not be reached,
	// so the locally cached image for the tag was used instead.
	DigestReasonPullFailedUsingCached = "PullFailedUsingCached"
	// DigestReasonLocalImage: the image exists only locally, with no registry digest.
	DigestReasonLocalImage = "LocalImage"
	// DigestReasonStaticTree: the digest hashes the published file tree of a
	// container-less static site.
	DigestReasonStaticTree = "StaticTree"
	// DigestReasonUnresolved: neither the registry nor the local cache knew
	// the tag; the node resolves it when it creates the container.
	DigestReasonUnresolved = "Unresolved"
)

// What the application controller observed for an attempt's image.
const (
	RolloutStateServing  = "serving"
	RolloutStateMismatch = "mismatch"
	RolloutStateFailed   = "failed"
	// RolloutStateSuperseded marks a once-serving attempt that a newer one replaced.
	RolloutStateSuperseded = "superseded"
)

// Reasons recorded on held and superseded attempts.
const (
	DeployReasonFrozen = "Frozen"
	// DeployReasonNodeOffline prefixes the reason of a deploy that waits for its server to reconnect.
	DeployReasonNodeOffline = "NodeOffline"
	// DeployReasonReleaseInterrupted ends the reason of a released hold that a restart sent back to held.
	DeployReasonReleaseInterrupted = "release interrupted by restart"

	DeployReasonSuperseded = "Superseded"
	DeployReasonStale      = "StaleCommit"
	// DeployReasonPolled marks a deploy the poller started for a missed webhook.
	DeployReasonPolled = "DetectedByPoll"
)

// SetDeployAttemptGateBlocked records whether a build, supply chain or secret scan gate holds an attempt back.
func (db *DB) SetDeployAttemptGateBlocked(ctx context.Context, id string, blocked bool) error {
	if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET gate_blocked = ? WHERE id = ?`, blocked, id); err != nil {
		return fmt.Errorf("store: set deploy attempt %q gate state: %w", id, err)
	}
	return nil
}

// DeployAttemptGateBlocked reports whether a gate refused the attempt, or refused a build of the
// same app and tag that no later deploy replaced, since the tag then names the refused image.
func (db *DB) DeployAttemptGateBlocked(ctx context.Context, id string) (bool, error) {
	var blocked bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM deploy_attempts a
			JOIN deploy_attempts b ON b.service_name = a.service_name AND b.image = a.image
			WHERE a.id = ? AND b.gate_blocked = 1 AND b.status != ?
			AND (b.id = a.id OR NOT EXISTS (
				SELECT 1 FROM deploy_attempts c
				WHERE c.service_name = b.service_name AND c.image = b.image AND c.status = ? AND c.started_at >= b.finished_at
			))
		)
	`, id, DeployAttemptStatusSucceeded, DeployAttemptStatusSucceeded).Scan(&blocked)
	if err != nil {
		return false, fmt.Errorf("store: read deploy attempt %q gate state: %w", id, err)
	}
	return blocked, nil
}

// SetDeployAttemptDigest records the content identity an attempt resolved to.
func (db *DB) SetDeployAttemptDigest(ctx context.Context, id, digest, reason string) error {
	res, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET image_digest = ?, digest_reason = ? WHERE id = ?`, digest, reason, id)
	if err != nil {
		return fmt.Errorf("store: set deploy attempt %q digest: %w", id, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrDeployAttemptNotFound
	}
	db.notifyAttempt(ctx, id)
	return nil
}

// SetDeployAttemptRollout records the rollout state of one attempt by id,
// for deploys with no container for the application controller to observe.
func (db *DB) SetDeployAttemptRollout(ctx context.Context, id, state string) error {
	defer db.noteChange(ChangeDeploys)
	var started string
	if state == RolloutStateServing {
		var err error
		if started, err = db.startServing(ctx, "?", id); err != nil {
			return fmt.Errorf("store: start serving deploy attempt %q: %w", id, err)
		}
	}
	res, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET rollout_state = ? WHERE id = ?`, state, id)
	if err != nil {
		return fmt.Errorf("store: set deploy attempt %q rollout: %w", id, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrDeployAttemptNotFound
	}
	if state == RolloutStateServing {
		if err := db.supersedeServingBefore(ctx, id); err != nil {
			return err
		}
		if started != "" && db.firstAnnounce(started) {
			db.notifyRollout(ctx, started)
		}
	}
	return nil
}

// RecordRollout stamps what is actually running onto the newest succeeded
// attempt that deployed image. It is a no-op when nothing changed, so the
// reconciler can call it on every pass without write amplification.
func (db *DB) RecordRollout(ctx context.Context, serviceName, image, state, runningImageID string) error {
	defer db.noteChange(ChangeDeploys)
	const newest = `(SELECT id FROM deploy_attempts WHERE service_name = ? AND image = ? AND status = ?
		ORDER BY started_at DESC LIMIT 1)`
	var started string
	switch state {
	case RolloutStateServing:
		var err error
		if started, err = db.startServing(ctx, newest, serviceName, image, DeployAttemptStatusSucceeded); err != nil {
			return fmt.Errorf("store: start serving %q: %w", serviceName, err)
		}
	case RolloutStateMismatch:
		// A mismatch announces nothing until it serves or fails; one that already served stays quiet.
		var served string
		err := db.QueryRowContext(ctx, `SELECT id FROM deploy_attempts WHERE id = `+newest+` AND rollout_state = ?`,
			serviceName, image, DeployAttemptStatusSucceeded, RolloutStateServing).Scan(&served)
		if err == nil {
			db.firstAnnounce(served)
		}
	}
	_, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET rollout_state = ?, running_image_id = ?
		WHERE id = (
			SELECT id FROM deploy_attempts
			WHERE service_name = ? AND image = ? AND status = ?
			ORDER BY started_at DESC LIMIT 1
		) AND (rollout_state != ? OR running_image_id != ?)
	`, state, runningImageID, serviceName, image, DeployAttemptStatusSucceeded, state, runningImageID)
	if err != nil {
		return fmt.Errorf("store: record rollout for %q: %w", serviceName, err)
	}
	if state != RolloutStateServing {
		return nil
	}
	var id string
	err = db.QueryRowContext(ctx, `
		SELECT id FROM deploy_attempts WHERE service_name = ? AND image = ? AND status = ?
		ORDER BY started_at DESC LIMIT 1`, serviceName, image, DeployAttemptStatusSucceeded).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: record rollout for %q: %w", serviceName, err)
	}
	if err := db.supersedeServingBefore(ctx, id); err != nil {
		return err
	}
	if started != "" && db.firstAnnounce(started) {
		db.notifyRollout(ctx, started)
	}
	return nil
}

// supersedeServingBefore marks every other serving attempt of the same app
// superseded once id serves, so only the live release claims to serve.
func (db *DB) supersedeServingBefore(ctx context.Context, id string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET rollout_state = ?
		WHERE rollout_state = ? AND id <> ?
		AND service_name = (SELECT service_name FROM deploy_attempts WHERE id = ?)`,
		RolloutStateSuperseded, RolloutStateServing, id, id)
	if err != nil {
		return fmt.Errorf("store: supersede serving attempts before %q: %w", id, err)
	}
	return nil
}

// RecordRolloutFailure flips the newest succeeded attempt that deployed
// image to failed: its container never passed readiness, so the
// "succeeded" recorded optimistically at trigger time no longer holds.
// An attempt already observed serving is history and is never rewritten.
func (db *DB) RecordRolloutFailure(ctx context.Context, serviceName, image, reason string) error {
	defer db.noteChange(ChangeDeploys)
	reason = secretmask.Mask(reason)
	// A row an inspect failure already announced only gets the real reason, quietly.
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET error = ?
		WHERE id = (
			SELECT id FROM deploy_attempts
			WHERE service_name = ? AND image = ? AND (status = ? OR `+inspectFailedSQL+`)
			ORDER BY started_at DESC LIMIT 1
		) AND `+inspectFailedSQL, reason, serviceName, image, DeployAttemptStatusSucceeded)
	if err != nil {
		return fmt.Errorf("store: record rollout failure for %q: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var id string
	err = db.QueryRowContext(ctx, `
		UPDATE deploy_attempts SET status = ?, rollout_state = ?, error = ?, finished_at = COALESCE(finished_at, ?)
		WHERE id = (
			SELECT id FROM deploy_attempts
			WHERE service_name = ? AND image = ? AND (status = ? OR `+inspectFailedSQL+`)
			ORDER BY started_at DESC LIMIT 1
		) AND rollout_state NOT IN (?, ?)
		RETURNING id
	`, DeployAttemptStatusFailed, RolloutStateFailed, reason, time.Now().UTC().Format(time.RFC3339Nano),
		serviceName, image, DeployAttemptStatusSucceeded, RolloutStateServing, RolloutStateSuperseded).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: record rollout failure for %q: %w", serviceName, err)
	}
	db.notifyRollout(ctx, id)
	return nil
}

// InspectFailureReasonPrefix marks an attempt failed only because the
// container runtime stayed unreachable, so a later pass can undo it.
const InspectFailureReasonPrefix = "container runtime unreachable: "

// inspectFailedSQL matches an attempt failed by RecordInspectFailure. substr
// is case-sensitive, unlike LIKE, and a real failure replaces the error text.
var inspectFailedSQL = fmt.Sprintf("(status = 'failed' AND substr(error, 1, %d) = '%s')", len(InspectFailureReasonPrefix), InspectFailureReasonPrefix)

// RecordInspectFailure fails the service's newest attempt when it deployed
// image and was not yet observed serving, and returns its id ("" when
// nothing changed). Older, serving, superseded or mismatched rows are never touched.
func (db *DB) RecordInspectFailure(ctx context.Context, serviceName, image, reason string) (string, error) {
	defer db.noteChange(ChangeDeploys)
	reason = secretmask.Mask(reason)
	var id string
	err := db.QueryRowContext(ctx, `
		UPDATE deploy_attempts SET status = ?, rollout_state = ?, error = ?, finished_at = COALESCE(finished_at, ?)
		WHERE id = (
			SELECT id FROM deploy_attempts WHERE service_name = ?
			ORDER BY started_at DESC LIMIT 1
		) AND image = ? AND status = ? AND rollout_state NOT IN (?, ?, ?, ?)
		RETURNING id
	`, DeployAttemptStatusFailed, RolloutStateFailed, reason, time.Now().UTC().Format(time.RFC3339Nano),
		serviceName, image, DeployAttemptStatusSucceeded,
		RolloutStateServing, RolloutStateSuperseded, RolloutStateMismatch, RolloutStateFailed).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: record inspect failure for %q: %w", serviceName, err)
	}
	db.notifyRollout(ctx, id)
	return id, nil
}

// RecoverInspectFailure restores the attempt RecordInspectFailure failed
// (id, or when empty the newest such row of image) to serving and
// supersedes older serving rows. Any other failure stays failed.
func (db *DB) RecoverInspectFailure(ctx context.Context, serviceName, image, id, runningImageID string) error {
	defer db.noteChange(ChangeDeploys)
	if id == "" {
		err := db.QueryRowContext(ctx, `
			SELECT id FROM deploy_attempts WHERE service_name = ? AND image = ? AND `+inspectFailedSQL+`
			ORDER BY started_at DESC LIMIT 1`, serviceName, image).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: find inspect failure for %q: %w", serviceName, err)
		}
	}
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET status = ?, rollout_state = ?, running_image_id = ?, error = '', reason = ''
		WHERE id = ? AND `+inspectFailedSQL, DeployAttemptStatusSucceeded, RolloutStateServing, runningImageID, id)
	if err != nil {
		return fmt.Errorf("store: recover inspect failure for %q: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err := db.supersedeServingBefore(ctx, id); err != nil {
		return err
	}
	db.notifyRollout(ctx, id)
	return nil
}

// RecoverRestartRollout flips the service's newest attempt back to
// succeeded when it is a restart of image that was marked failed but the
// container has since come up ready. Other sources stay failed, and a
// newer attempt of any kind is never touched. Safe to call every pass.
func (db *DB) RecoverRestartRollout(ctx context.Context, serviceName, image string) error {
	defer db.noteChange(ChangeDeploys)
	_, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET status = ?, rollout_state = ?, error = '', reason = ''
		WHERE id = (
			SELECT id FROM deploy_attempts WHERE service_name = ?
			ORDER BY started_at DESC LIMIT 1
		) AND image = ? AND source = ? AND status = ?
	`, DeployAttemptStatusSucceeded, RolloutStateServing, serviceName, image, DeployAttemptSourceRestart, DeployAttemptStatusFailed)
	if err != nil {
		return fmt.Errorf("store: recover restart rollout for %q: %w", serviceName, err)
	}
	return nil
}

// ListHeldDeployAttempts returns every held attempt, oldest first.
func (db *DB) ListHeldDeployAttempts(ctx context.Context) ([]DeployAttempt, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+deployAttemptColumns+`
		FROM deploy_attempts WHERE status = ?
		ORDER BY started_at ASC
	`, DeployAttemptStatusHeld)
	if err != nil {
		return nil, fmt.Errorf("store: list held deploy attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployAttempt
	for rows.Next() {
		a, err := scanDeployAttempt(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan held deploy attempt: %w", err)
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate held deploy attempts: %w", err)
	}
	return out, nil
}

// dropHeldVariables removes variables, build args and a queued build body from a held request once nothing can replay it.
const dropHeldVariables = `held_request = CASE WHEN json_valid(held_request)
	THEN json_remove(held_request, '$.compose_variables_sealed', '$.build_args', '$.build_args_sealed',
		'$.build', '$.build_sealed') ELSE held_request END`

// dropHeldVariablesIf is dropHeldVariables behind one bound flag, for updates whose target status varies.
const dropHeldVariablesIf = `held_request = CASE WHEN ? AND json_valid(held_request)
	THEN json_remove(held_request, '$.compose_variables_sealed', '$.build_args', '$.build_args_sealed',
		'$.build', '$.build_sealed') ELSE held_request END`

// deployAttemptSettled reports whether status is final, so its held request is never replayed.
func deployAttemptSettled(status string) bool {
	switch status {
	case DeployAttemptStatusSucceeded, DeployAttemptStatusFailed, DeployAttemptStatusSuperseded,
		DeployAttemptStatusCanceled, DeployAttemptStatusRefused:
		return true
	}
	return false
}

// dropSettledHeldBuildArgs clears build args and queued build bodies that older versions left on finished
// attempts. Only settled statuses are listed, so a row that can still replay keeps its values.
func (db *DB) dropSettledHeldBuildArgs(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET `+dropHeldVariables+`
		WHERE status IN (?, ?, ?, ?, ?)
		AND CASE WHEN json_valid(held_request)
			THEN COALESCE(json_type(held_request, '$.build_args'), json_type(held_request, '$.build')) END IS NOT NULL
	`, DeployAttemptStatusSucceeded, DeployAttemptStatusFailed, DeployAttemptStatusSuperseded,
		DeployAttemptStatusCanceled, DeployAttemptStatusRefused)
	if err != nil {
		return fmt.Errorf("store: clear build args on finished deploy attempts: %w", err)
	}
	return nil
}

// TransitionDeployAttempt moves an attempt from one status to another only
// if it is still in from, so two releasers can never both act on it. A
// terminal to status also stamps finished_at. Reports whether it moved.
func (db *DB) TransitionDeployAttempt(ctx context.Context, id, from, to, reason string) (bool, error) {
	defer db.noteChange(ChangeDeploys)
	reason = secretmask.Mask(reason)
	var finished sql.NullString
	if to != DeployAttemptStatusRunning && to != DeployAttemptStatusHeld {
		finished = sql.NullString{String: time.Now().UTC().Format(time.RFC3339Nano), Valid: true}
	}
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET status = ?, reason = ?, finished_at = COALESCE(?, finished_at), `+dropHeldVariablesIf+`
		WHERE id = ? AND status = ?
	`, to, reason, finished, deployAttemptSettled(to), id, from)
	if err != nil {
		return false, fmt.Errorf("store: transition deploy attempt %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: transition deploy attempt %q: rows affected: %w", id, err)
	}
	return n > 0, nil
}

// SetDeployAttemptSequence records the trigger order on an attempt row that was queued without one.
func (db *DB) SetDeployAttemptSequence(ctx context.Context, id string, seq int64) error {
	if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET sequence = ? WHERE id = ?`, seq, id); err != nil {
		return fmt.Errorf("store: set deploy attempt %q sequence: %w", id, err)
	}
	return nil
}

// SetDeployAttemptReplayDone marks a held or queued attempt whose replay returned with nothing left to write. The mark
// lives in the held request, so it goes with it; a row without one has nothing to replay and is left alone.
func (db *DB) SetDeployAttemptReplayDone(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET held_request = json_set(held_request, '$.replay_done', json('true'))
		WHERE id = ? AND json_valid(held_request)
	`, id); err != nil {
		return fmt.Errorf("store: mark replay of deploy attempt %q done: %w", id, err)
	}
	return nil
}

// ParkHeldDeployForNode rewrites a still held attempt so it waits for an offline server. It reports whether the row was still held.
func (db *DB) ParkHeldDeployForNode(ctx context.Context, id, heldRequest, reason string) (bool, error) {
	defer db.noteChange(ChangeDeploys)
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET held_request = ?, reason = ? WHERE id = ? AND status = ?
	`, heldRequest, secretmask.Mask(reason), id, DeployAttemptStatusHeld)
	if err != nil {
		return false, fmt.Errorf("store: park held deploy attempt %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: park held deploy attempt %q: rows affected: %w", id, err)
	}
	return n > 0, nil
}

// SetDeployAttemptReason records why an attempt was held, superseded or
// allowed through a freeze.
func (db *DB) SetDeployAttemptReason(ctx context.Context, id, reason string) error {
	reason = secretmask.Mask(reason)
	if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET reason = ? WHERE id = ?`, reason, id); err != nil {
		return fmt.Errorf("store: set deploy attempt %q reason: %w", id, err)
	}
	return nil
}
