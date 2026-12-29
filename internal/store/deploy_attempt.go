package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"

	"github.com/glincker/levelrail/internal/spec"
)

// DeployAttempt is one row-per-attempt entry in the deploy_attempts
// table: real deploy history, closing the gap left by
// reconcile_status/UpsertConditions only ever keeping the latest
// condition per (controller, type) pair. Minted by all three real
// trigger paths (the plain image-tag deploy, the manual git-source
// build, and the unattended git-push webhook), one row per call.
type DeployAttempt struct {
	// ID is an opaque, mint-time-random identifier from
	// NewDeployAttemptID, not a database-assigned sequence: see that
	// function's own doc comment for why.
	ID          string
	ServiceName string
	// Image is the tag this attempt deploys (or is trying to build and
	// deploy). For the plain image-tag path this is exactly the
	// caller-supplied tag; for the two build-triggering paths it is
	// computed the same way internal/deploy's own deployDockerfile
	// computes it (ImageRepo + ":" + CommitSHA), known before the build
	// even starts, so a failed build's attempt row still shows what tag
	// it was trying to produce.
	Image string
	// CommitSHA is the git commit this attempt built from, empty for the
	// plain image-tag trigger path (DeployAttemptSourceImage), which has
	// no associated commit.
	CommitSHA string
	// Source is one of the DeployAttemptSource* constants.
	Source string
	// Status is one of the DeployAttemptStatus* constants.
	Status    string
	StartedAt time.Time
	// FinishedAt is nil until FinishDeployAttempt is called.
	FinishedAt *time.Time
	// Error is the attempt's failure detail, set only when Status is
	// DeployAttemptStatusFailed. Unlike an HTTP error response (see
	// internal/api/builds.go's handleTriggerBuild doc comment on why
	// that response body stays non-leaky), this is stored for an
	// authenticated operator's own later inspection via
	// GET /api/v1/apps/{name}/deploy-attempts, the same trust boundary
	// GetConditions' Message field already crosses for reconcile
	// failures.
	Error string

	// Snapshot is this attempt's service configuration at trigger time
	// (migrations/0086), built by NewDeployAttemptSnapshot from the
	// DesiredService the trigger handler already has in hand. Zero value
	// for every attempt recorded before that migration.
	Snapshot DeployAttemptSnapshot

	// DetectedFramework is the human-readable framework name (migrations/
	// 0119) the create-app-from-git wizard's pre-flight detection
	// reported, e.g. "Node.js". Empty for any attempt that skipped that
	// step (the CLI, a git-push webhook, or an attempt recorded before
	// this column existed).
	DetectedFramework string

	// ImageDigest is the content identity this attempt resolved to: a
	// registry digest for a pulled image, or the local image ID of a build.
	ImageDigest string
	// DigestReason says how ImageDigest was obtained, one of the
	// DigestReason* constants.
	DigestReason string
	// RolloutState is what the application controller last observed for
	// this attempt's image: one of the RolloutState* constants, empty until
	// the controller has looked.
	RolloutState   string
	RunningImageID string
	// Sequence is the per-service trigger order (NextDeploySequence).
	Sequence int64
	// Reason explains a held or superseded attempt (Frozen, Superseded, Stale).
	Reason string
	// HeldRequest is the JSON a held or queued attempt needs to be replayed.
	HeldRequest string
	// QueuedAt is when the attempt entered the queue, nil if it never queued.
	QueuedAt *time.Time
	// SupersededBy is the newer attempt that replaced a queued one.
	SupersededBy string
	// CanceledBy is who canceled the attempt.
	CanceledBy string

	// Branch, CommitMessage and Author come from the push payload
	// (migrations/0149), empty when the trigger carried none.
	Branch        string
	CommitMessage string
	Author        string

	// RerunOf is the attempt this one retried or rebuilt, empty when the
	// attempt is not a rerun.
	RerunOf string
}

// DeployAttemptEnvKind classifies one env var key captured in a
// DeployAttemptSnapshot: whether its value is safe to snapshot at all.
type DeployAttemptEnvKind string

const (
	// DeployAttemptEnvKindLiteral is an ordinary env var
	// (DesiredService.Env): its Value is snapshotted and diffable.
	DeployAttemptEnvKindLiteral DeployAttemptEnvKind = "literal"
	// DeployAttemptEnvKindSecret is a { secret: true } env var
	// (DesiredService.SecretEnv): only its key is ever snapshotted, never
	// a value or anything derived from one.
	DeployAttemptEnvKindSecret DeployAttemptEnvKind = "secret"
	// DeployAttemptEnvKindDatabase is a { from: ... } env var
	// (DesiredService.DatabaseEnv): resolved from a managed database's
	// live connection details at container-create time, so there is no
	// stable value to snapshot even though it isn't secret-backed.
	DeployAttemptEnvKindDatabase DeployAttemptEnvKind = "database"
	// DeployAttemptEnvKindVault is a { vault: ... } env var
	// (DesiredService.VaultEnv): resolved live from an external Vault
	// instance at container-create time, the same "no stable value to
	// snapshot" reasoning DeployAttemptEnvKindDatabase already gives.
	DeployAttemptEnvKindVault DeployAttemptEnvKind = "vault"
)

// DeployAttemptEnvKey is one env var key captured in a
// DeployAttemptSnapshot. Value is only ever populated for Kind
// DeployAttemptEnvKindLiteral: a secret- or database-backed key never
// carries a value here, matching how DesiredService.SecretEnv itself
// holds names only (see that field's own doc comment).
type DeployAttemptEnvKey struct {
	Key   string               `json:"key"`
	Kind  DeployAttemptEnvKind `json:"kind"`
	Value string               `json:"value,omitempty"`
}

// DeployAttemptSnapshot is the subset of DesiredService captured per
// deploy attempt (migrations/0086), closing the gap
// docs/roadmap.md's deploy-comparison entry describes: before this,
// only Image/CommitSHA/Source/Status/timestamps were ever recorded per
// attempt.
type DeployAttemptSnapshot struct {
	Env      []DeployAttemptEnvKey `json:"env,omitempty"`
	Port     int                   `json:"port,omitempty"`
	HostPort *int                  `json:"host_port,omitempty"`
	// BindAddress mirrors DesiredService.BindAddress
	// (migrations/0103_service_bind_address.sql).
	BindAddress string            `json:"bind_address,omitempty"`
	Domains     []string          `json:"domains,omitempty"`
	Resources   *ServiceResources `json:"resources,omitempty"`
	// Health, Replicas, Strategy, Volumes, and Labels mirror
	// DesiredService's own fields of the same name, closing the
	// remaining gap this migration's own comment named.
	Health   *ServiceHealth    `json:"health,omitempty"`
	Replicas int               `json:"replicas,omitempty"`
	Strategy string            `json:"strategy,omitempty"`
	Volumes  []ServiceVolume   `json:"volumes,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
	// Processes is the web, worker and release config this attempt ran with.
	// Without ProcessesRecorded the attempt predates the capture.
	Processes         map[string]spec.Process `json:"processes,omitempty"`
	ProcessesRecorded bool                    `json:"processes_recorded,omitempty"`
	// Without MountsRecorded the attempt predates the capture of host mounts and extra ports.
	BindMounts     []ServiceBindMount `json:"bind_mounts,omitempty"`
	PublishedPorts []PublishedPort    `json:"published_ports,omitempty"`
	MountsRecorded bool               `json:"mounts_recorded,omitempty"`
}

// NewDeployAttemptSnapshot builds svc's config snapshot at the moment a
// deploy attempt is triggered. Env keys are sorted for a stable JSON
// encoding, so two snapshots of an unchanged config marshal identically.
func NewDeployAttemptSnapshot(svc DesiredService) DeployAttemptSnapshot {
	envKeys := make([]string, 0, len(svc.Env)+len(svc.SecretEnv)+len(svc.DatabaseEnv)+len(svc.VaultEnv))
	for k := range svc.Env {
		envKeys = append(envKeys, k)
	}
	for k := range svc.DatabaseEnv {
		envKeys = append(envKeys, k)
	}
	for k := range svc.VaultEnv {
		envKeys = append(envKeys, k)
	}
	envKeys = append(envKeys, SecretEnvNames(svc.SecretEnv)...)
	sort.Strings(envKeys)

	secretSet := make(map[string]bool, len(svc.SecretEnv))
	for _, ref := range svc.SecretEnv {
		secretSet[ref.Name] = true
	}

	var env []DeployAttemptEnvKey
	seen := make(map[string]bool, len(envKeys))
	for _, k := range envKeys {
		if seen[k] {
			continue
		}
		seen[k] = true
		_, fromDatabase := svc.DatabaseEnv[k]
		_, fromVault := svc.VaultEnv[k]
		switch {
		case secretSet[k]:
			env = append(env, DeployAttemptEnvKey{Key: k, Kind: DeployAttemptEnvKindSecret})
		case fromDatabase:
			env = append(env, DeployAttemptEnvKey{Key: k, Kind: DeployAttemptEnvKindDatabase})
		case fromVault:
			env = append(env, DeployAttemptEnvKey{Key: k, Kind: DeployAttemptEnvKindVault})
		default:
			env = append(env, DeployAttemptEnvKey{Key: k, Kind: DeployAttemptEnvKindLiteral, Value: svc.Env[k]})
		}
	}

	var hostPort *int
	if svc.HostPort != nil {
		p := *svc.HostPort
		hostPort = &p
	}

	snap := DeployAttemptSnapshot{
		Env:         env,
		Port:        svc.Port,
		HostPort:    hostPort,
		BindAddress: svc.BindAddress,
		Domains:     svc.Domains,
		Resources:   svc.Resources,
		Health:      svc.Health,
		Replicas:    svc.Replicas,
		Strategy:    svc.Strategy,
		Volumes:     svc.Volumes,
		Labels:      svc.Labels,

		BindMounts:     svc.BindMounts,
		PublishedPorts: svc.PublishedPorts,
		MountsRecorded: true,
	}
	// Only a save that replaces the definitions knows them here; the store records the rest.
	if svc.ProcessUpdate != nil {
		snap.Processes, snap.ProcessesRecorded = *svc.ProcessUpdate, true
	}
	return snap
}

// Deploy attempt lifecycle. There is no "pending" state distinct from
// "running": every trigger handler saves the row and immediately begins
// work (SaveDesiredService for the plain path, Pipeline.Deploy for the
// two build-triggering paths) in the same call, so there is no
// observable gap between "queued" and "started" worth a separate status
// value.
const (
	DeployAttemptStatusRunning   = "running"
	DeployAttemptStatusSucceeded = "succeeded"
	DeployAttemptStatusFailed    = "failed"
	// DeployAttemptStatusHeld is an automatic deploy parked by a freeze
	// window, replayed once the window ends.
	DeployAttemptStatusHeld = "held"
	// DeployAttemptStatusAwaitingApproval is a deploy parked until a replay
	// approval is decided. The freeze releaser never touches it.
	DeployAttemptStatusAwaitingApproval = "awaiting_approval"
	// DeployAttemptStatusSuperseded is a deploy that never wrote desired
	// state because a newer one already had.
	DeployAttemptStatusSuperseded = "superseded"
	// DeployAttemptStatusQueued is a deploy waiting for another deploy of
	// the same app, a freeze window or build capacity.
	DeployAttemptStatusQueued = "queued"
	// DeployAttemptStatusCanceled is a deploy stopped by an operator before
	// it wrote desired state.
	DeployAttemptStatusCanceled = "canceled"
	// DeployAttemptStatusPending is a change accepted for an offline node on
	// the operator's say-so; the node applies it when it reconnects.
	DeployAttemptStatusPending = "pending"
	// DeployAttemptStatusRefused is a deploy or build a node guard turned away
	// before any work started; Reason holds the guard code, Error the message.
	DeployAttemptStatusRefused = "refused"
)

// Deploy attempt trigger sources, one per real call site: the
// unattended git-push webhook (internal/webhook), a manual git-source
// build triggered from the dashboard (internal/api/deploy_attempts.go's
// beginBuildDeployAttempt), a plain image-tag create/update/redeploy/
// rollback with no build step (internal/api/deploys.go's
// recordPlainDeployAttempt), a Docker Compose file or service template
// fanning out into one or more services under one app
// (internal/api/apps_compose.go's handleDeployCompose), promoting
// another app's image across environments within the same project
// (internal/api/promote.go's handlePromoteApp), and an unattended
// crashloop auto-rollback (internal/alerting.MaybeAutoRollback, gated on
// DesiredService.AutoRollbackOnCrashloop) driving internal/deploy.
// TriggerImageDeploy, the same shared path DeployAttemptSourceImage's
// own manual rollback already goes through.
const (
	DeployAttemptSourceWebhook      = "webhook"
	DeployAttemptSourceGitPush      = "git_push"
	DeployAttemptSourceManual       = "manual"
	DeployAttemptSourceImage        = "image"
	DeployAttemptSourceCompose      = "compose"
	DeployAttemptSourcePromote      = "promote"
	DeployAttemptSourceAutoRollback = "auto_rollback"
	// DeployAttemptSourceRestart marks a restart of the running release:
	// same image, fresh container. It has its own row so a failed restart
	// never rewrites the deploy it re-ran.
	DeployAttemptSourceRestart = "restart"
	// DeployAttemptSourceStart marks starting a stopped app: it gives a
	// waiter an attempt that turns healthy only once the new container serves.
	DeployAttemptSourceStart = "start"
	// DeployAttemptSourceStop marks a stop queued while the app's node was offline.
	DeployAttemptSourceStop = "stop"
	// DeployAttemptSourceClone marks the first deploy of an app created
	// by cloning a whole environment (internal/api/environment_clone.go's
	// handleCloneEnvironment): a fresh app, same shape as the plain
	// image-tag path, just recorded under its own source so deploy
	// history can tell "created by cloning environment X" apart from an
	// ordinary manual create.
	DeployAttemptSourceClone = "clone"
	// DeployAttemptSourceSchedule marks a redeploy internal/scheduledeploy.
	// Scheduler fired for a due store.AppSchedule: the latest commit on
	// its configured branch, deployed through the same
	// internal/api.deployFromGitSourceAs path a webhook push uses.
	DeployAttemptSourceSchedule = "schedule"
	// DeployAttemptSourcePoll marks a deploy the git source poller started because a webhook never arrived.
	DeployAttemptSourcePoll = "poll"
	// DeployAttemptSourceUpload marks a build from a directory uploaded by the CLI instead of a git checkout.
	DeployAttemptSourceUpload = "upload"
	// DeployAttemptSourcePRComment marks a deploy or rollback a write-access user ran with a /levelrail pull request comment.
	DeployAttemptSourcePRComment = "pr_comment"
)

// deployAttemptIDPrefix mirrors internal/api/tokens.go's "tok_" prefix
// convention, adapted to this table: a short, greppable tag on an
// otherwise-opaque random ID, useful in logs and URLs.
const deployAttemptIDPrefix = "dep_"

// NewDeployAttemptID generates an opaque, URL-safe deploy-attempt
// identifier, minted the same way internal/api/tokens.go's
// randomTokenID mints an API token ID (fixed-length crypto/rand bytes,
// base64 URL encoding, a short prefix). Exported and placed in this
// package, unlike
// randomTokenID which stays private to internal/api: more than one
// package needs to mint one of these. The plain image-tag and manual
// build triggers both live in internal/api, but the git webhook
// receiver (internal/webhook) is a separate package needing the
// identical scheme, and duplicating the byte-length/encoding choice in
// two places would risk them silently drifting apart.
func NewDeployAttemptID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate deploy attempt id: %w", err)
	}
	return deployAttemptIDPrefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// SaveDeployAttempt inserts a new deploy attempt row. Unlike
// SaveDesiredService, this is insert-only, never an upsert: an attempt
// ID is minted fresh by every trigger call (NewDeployAttemptID), so a
// second SaveDeployAttempt for the same ID would only ever indicate a
// caller bug, not a legitimate retry, and is left to fail on the
// primary key constraint rather than silently overwriting history.
func (db *DB) SaveDeployAttempt(ctx context.Context, a DeployAttempt) error {
	defer db.noteChange(ChangeDeploys)
	snapshotJSON, err := json.Marshal(a.Snapshot)
	if err != nil {
		return fmt.Errorf("store: save deploy attempt %q: marshal snapshot: %w", a.ID, err)
	}
	queuedAt := ""
	if a.QueuedAt != nil {
		queuedAt = a.QueuedAt.UTC().Format(time.RFC3339Nano)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO deploy_attempts (id, service_name, image, commit_sha, source, status, started_at, finished_at, error, config_snapshot, detected_framework, image_digest, digest_reason, sequence, reason, held_request, queued_at, branch, commit_message, author, rerun_of)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))
	`, a.ID, a.ServiceName, a.Image, a.CommitSHA, a.Source, a.Status, a.StartedAt.UTC().Format(time.RFC3339Nano), string(snapshotJSON), a.DetectedFramework, a.ImageDigest, a.DigestReason, a.Sequence, a.Reason, a.HeldRequest, queuedAt, a.Branch, a.CommitMessage, a.Author, a.RerunOf)
	if err != nil {
		return fmt.Errorf("store: save deploy attempt %q: %w", a.ID, err)
	}
	return nil
}

// SetDeployAttemptCommit re-points a still-running attempt at the commit
// its checkout resolved to, for a trigger given a branch or tag rather
// than a hash. Image must be the tag actually built, since a rollback
// deploys this row's image by name.
func (db *DB) SetDeployAttemptCommit(ctx context.Context, id, image, commitSHA string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET image = ?, commit_sha = ? WHERE id = ?
	`, image, commitSHA, id)
	if err != nil {
		return fmt.Errorf("store: set deploy attempt %q commit: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set deploy attempt %q commit: rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrDeployAttemptNotFound
	}
	return nil
}

// ErrDeployAttemptNotFound is returned by GetDeployAttempt and
// FinishDeployAttempt when no row has the given ID.
var ErrDeployAttemptNotFound = errors.New("store: deploy attempt not found")

// FinishDeployAttempt marks a deploy attempt's terminal outcome: called
// exactly once per attempt, when the triggering handler's call to
// internal/deploy.Pipeline.Deploy (or, for the plain image-tag path,
// SaveDesiredService) returns. errMsg should be empty for a succeeded
// attempt; status is not validated against a fixed enum here (the three
// call sites already only ever pass one of the two terminal
// DeployAttemptStatus* constants), matching UpsertConditions' own
// "caller controls the vocabulary" convention for status strings
// elsewhere in this package.
func (db *DB) FinishDeployAttempt(ctx context.Context, id, status string, finishedAt time.Time, errMsg string) error {
	defer db.noteChange(ChangeDeploys)
	errMsg = secretmask.Mask(errMsg)
	var errVal sql.NullString
	if errMsg != "" {
		errVal = sql.NullString{String: errMsg, Valid: true}
	}
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET status = ?, finished_at = ?, error = ?, `+dropHeldVariablesIf+` WHERE id = ? AND status NOT IN (?, ?)
		AND NOT (finished_at IS NOT NULL AND (COALESCE(reason, '') LIKE 'recovered: %' OR COALESCE(reason, '') LIKE 'stalled: %' OR COALESCE(reason, '') LIKE 'orphaned: %'))
	`, status, finishedAt.UTC().Format(time.RFC3339Nano), errVal, deployAttemptSettled(status), id, DeployAttemptStatusCanceled, DeployAttemptStatusSuperseded)
	if err != nil {
		return fmt.Errorf("store: finish deploy attempt %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: finish deploy attempt %q: rows affected: %w", id, err)
	}
	if n == 0 {
		return db.requireDeployAttempt(ctx, id)
	}
	if status == DeployAttemptStatusSucceeded {
		if err := recordAttemptProcesses(ctx, db.ExecContext, id, false); err != nil {
			return err
		}
		if err := db.recordAttemptImageBytes(ctx, id); err != nil {
			return err
		}
		db.notifyAttempt(ctx, id)
	}
	return nil
}

// FailOrphanedDeployAttempts marks every still-"running" deploy attempt
// as failed: called once at control-plane startup, before anything can
// create a new one, so a "running" row at that moment can only mean the
// process that owned it is gone (crash, OOM, restart) and it will never
// get its own FinishDeployAttempt call. Returns the number of rows
// fixed.
func (db *DB) FailOrphanedDeployAttempts(ctx context.Context, finishedAt time.Time) (int, error) {
	defer db.noteChange(ChangeDeploys)
	// A released held deploy goes back to held so the releaser replays it.
	if _, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET status = ?, reason = ?
		WHERE status = ? AND held_request != ''
	`, DeployAttemptStatusHeld, DeployReasonFrozen+": "+DeployReasonReleaseInterrupted, DeployAttemptStatusRunning); err != nil {
		return 0, fmt.Errorf("store: requeue interrupted held deploy attempts: %w", err)
	}
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET status = ?, finished_at = ?, error = ?
		WHERE status = ?
	`, DeployAttemptStatusFailed, finishedAt.UTC().Format(time.RFC3339Nano),
		"control plane restarted before this deploy finished", DeployAttemptStatusRunning)
	if err != nil {
		return 0, fmt.Errorf("store: fail orphaned deploy attempts: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: fail orphaned deploy attempts: rows affected: %w", err)
	}
	return int(n), nil
}

// ExistingDeployAttemptIDs reports which of ids still have an attempt row; ids must fit one statement.
func (db *DB) ExistingDeployAttemptIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := db.reader().QueryContext(ctx, `SELECT id FROM deploy_attempts WHERE id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: existing deploy attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan deploy attempt id: %w", err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate deploy attempt ids: %w", err)
	}
	return out, nil
}

// GetDeployAttempt returns one deploy attempt by ID, or
// ErrDeployAttemptNotFound if no such row exists. Used by the SSE log
// stream handler (internal/api/deploys.go) to decide whether an
// attempt is still in progress (serve a live tail) or already finished
// (serve a full persisted replay), see that handler's own doc comment.
func (db *DB) GetDeployAttempt(ctx context.Context, id string) (*DeployAttempt, error) {
	row := db.reader().QueryRowContext(ctx, `
		SELECT `+deployAttemptColumns+`
		FROM deploy_attempts WHERE id = ?
	`, id)
	a, err := scanDeployAttempt(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDeployAttemptNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get deploy attempt %q: %w", id, err)
	}
	return a, nil
}

// ListDeployAttempts returns every attempt for serviceName, newest
// first. A service with no attempts yet returns an empty (nil) slice and
// a nil error, not an error, the same "absence is not an error"
// convention GetConditions/QueryLogs already establish. The API pages
// the result by (started_at, id) keyset, which this order makes stable.
func (db *DB) ListDeployAttempts(ctx context.Context, serviceName string) ([]DeployAttempt, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+deployAttemptColumns+`
		FROM deploy_attempts
		WHERE service_name = ?
		ORDER BY started_at DESC, id DESC
	`, serviceName)
	if err != nil {
		return nil, fmt.Errorf("store: list deploy attempts for %q: %w", serviceName, err)
	}
	defer func() { _ = rows.Close() }()

	var out []DeployAttempt
	for rows.Next() {
		a, err := scanDeployAttempt(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan deploy attempt row: %w", err)
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate deploy attempt rows: %w", err)
	}
	return out, nil
}

const deployAttemptColumns = "id, service_name, image, commit_sha, source, status, started_at, finished_at, error, config_snapshot, detected_framework, image_digest, digest_reason, rollout_state, running_image_id, sequence, reason, held_request, branch, commit_message, author, queued_at, superseded_by, canceled_by, rerun_of"

func scanDeployAttempt(scan func(dest ...any) error) (*DeployAttempt, error) {
	var (
		a                     DeployAttempt
		startedAt             string
		finishedAt, errString sql.NullString
		snapshotJSON          string
		queuedAt              string
		rerunOf               sql.NullString
	)
	if err := scan(&a.ID, &a.ServiceName, &a.Image, &a.CommitSHA, &a.Source, &a.Status, &startedAt, &finishedAt, &errString, &snapshotJSON, &a.DetectedFramework, &a.ImageDigest, &a.DigestReason, &a.RolloutState, &a.RunningImageID, &a.Sequence, &a.Reason, &a.HeldRequest, &a.Branch, &a.CommitMessage, &a.Author, &queuedAt, &a.SupersededBy, &a.CanceledBy, &rerunOf); err != nil {
		return nil, err
	}
	if snapshotJSON != "" {
		if err := json.Unmarshal([]byte(snapshotJSON), &a.Snapshot); err != nil {
			return nil, fmt.Errorf("unmarshal config_snapshot: %w", err)
		}
	}

	started, err := time.Parse(time.RFC3339Nano, startedAt)
	if err != nil {
		return nil, fmt.Errorf("parse started_at %q: %w", startedAt, err)
	}
	a.StartedAt = started

	if finishedAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, finishedAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse finished_at %q: %w", finishedAt.String, err)
		}
		a.FinishedAt = &t
	}
	a.Error = errString.String
	a.RerunOf = rerunOf.String
	if queuedAt != "" {
		t, err := time.Parse(time.RFC3339Nano, queuedAt)
		if err != nil {
			return nil, fmt.Errorf("parse queued_at %q: %w", queuedAt, err)
		}
		a.QueuedAt = &t
	}

	return &a, nil
}

// RerunChainPosition returns the 1-based position of id in its rerun
// chain by following parent links, stopping at maxDepth and on a cycle
// so corrupt data cannot loop. parent returns "" for a root or unknown id.
func RerunChainPosition(id string, parent func(id string) string, maxDepth int) int {
	seen := map[string]bool{id: true}
	pos := 1
	for cur := parent(id); cur != "" && pos < maxDepth; cur = parent(cur) {
		if seen[cur] {
			break
		}
		seen[cur] = true
		pos++
	}
	return pos
}
