package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// App event kinds recorded in app_events. Deploys and rollbacks are not
// events: the timeline derives them from deploy attempts.
const (
	AppEventRestart = "restart"
	// AppEventDeployInterrupted marks a deploy a control plane restart cut short.
	AppEventDeployInterrupted = "deploy_interrupted"
	AppEventEnvChange         = "env_change"
	AppEventSecretChange      = "secret_change"
	AppEventConfigChange      = "config_change"
	AppEventScale             = "scale"
	// AppEventEnvContract marks a deploy that met missing, empty or malformed contract keys.
	AppEventEnvContract = "env_contract"
	// AppEventMigrationCheck records a migration safety warning on a deploy held for approval.
	AppEventMigrationCheck = "migration_check"
	AppEventSuspend        = "suspend"
	AppEventResume         = "resume"
	// AppEventSlept and AppEventWoke mark sleep-when-idle stopping and starting an app.
	AppEventSlept = "slept"
	AppEventWoke  = "woke"
	// AppEventWakeFailed marks the first failed wake since the app last woke healthy.
	AppEventWakeFailed     = "wake_failed"
	AppEventFreezeOverride = "freeze_override"
	// AppEventPublishLock, AppEventPublishUnlock and AppEventPublishHeld mark the publish lock being taken, lifted and a held build going live.
	AppEventPublishLock   = "publish_lock"
	AppEventPublishUnlock = "publish_unlock"
	AppEventPublishHeld   = "publish_held"
	// AppEventScanGateOverride marks an operator letting a scan-blocked release through.
	AppEventScanGateOverride = "scan_gate_override"
	// AppEventScanExceptionAdded and AppEventScanExceptionRemoved mark a CVE exception on the scan gate being saved or deleted.
	AppEventScanExceptionAdded   = "scan_exception_added"
	AppEventScanExceptionRemoved = "scan_exception_removed"
	// AppEventReservedSecretOwner marks the reconciler refusing secrets to an app named like a control plane namespace.
	AppEventReservedSecretOwner = "reserved_secret_owner"
	// AppEventDatabaseRefRefused marks the reconciler refusing a database reference bound to another database instance or team.
	AppEventDatabaseRefRefused = "database_ref_refused"
	// AppEventLegacyVaultPathRefused marks the reconciler refusing an unvetted legacy Vault path outside the allowed prefixes.
	AppEventLegacyVaultPathRefused = "legacy_vault_path_refused"
	// AppEventVolumeOverlapStateful marks a volume overlap opt-out on an image that looks like a database or broker.
	AppEventVolumeOverlapStateful = "volume_overlap_stateful"
	// AppEventImageRebuild marks the one automatic rebuild of a built image removed from the server; Keys holds the image ref.
	AppEventImageRebuild = "image_rebuild"
	// AppEventImageSignature records an image signature check at deploy: verified, warned or blocked.
	AppEventImageSignature = "image_signature"
	// AppEventImageLost marks a built image removed from the server that was not rebuilt automatically.
	AppEventImageLost = "image_lost"
	// AppEventSelfHeal marks a repair the reconciler made on its own; Detail starts with the reason code.
	AppEventSelfHeal = "self_heal"
	// AppEventContainerStop is one measured stop of a container, Detail says if it had to be killed.
	AppEventContainerStop = "container_stop"
	// AppEventWorkerStop is AppEventContainerStop for a worker process.
	AppEventWorkerStop = "worker_stop"
)

const (
	appEventTimeFormat       = "2006-01-02T15:04:05.000000000Z"
	appEventIDPrefix         = "evt_"
	defaultAppEventListLimit = 50
)

// AppEvent is one recorded config or lifecycle change. Keys holds env or
// secret key names only, never values.
type AppEvent struct {
	ID        string
	AppName   string
	Kind      string
	Actor     string
	Title     string
	Detail    string
	Keys      []string
	CreatedAt time.Time
}

// AppEventCursor is the (time, id) position after which ListAppEvents resumes.
type AppEventCursor struct {
	At time.Time
	ID string
}

// NewAppEventID mints an opaque event ID.
func NewAppEventID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("store: mint app event id: %w", err)
	}
	return appEventIDPrefix + hex.EncodeToString(b[:]), nil
}

// AddAppEvent records e, minting its ID and timestamp when unset.
func (db *DB) AddAppEvent(ctx context.Context, e AppEvent) error {
	if e.ID == "" {
		id, err := NewAppEventID()
		if err != nil {
			return err
		}
		e.ID = id
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	keys := e.Keys
	if keys == nil {
		keys = []string{}
	}
	e.Title, e.Detail = secretmask.Mask(e.Title), secretmask.Mask(e.Detail)
	keysJSON, err := json.Marshal(keys)
	if err != nil {
		return fmt.Errorf("store: marshal app event keys: %w", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO app_events (id, app_name, kind, actor, title, detail, keys, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, e.ID, e.AppName, e.Kind, e.Actor, e.Title, e.Detail, string(keysJSON), e.CreatedAt.UTC().Format(appEventTimeFormat))
	if err != nil {
		return fmt.Errorf("store: add app event for %q: %w", e.AppName, err)
	}
	return nil
}

// ListAppEvents returns name's events newest first, strictly older than
// before when non-nil, restricted to kinds when any are given. after, when
// non-zero, keeps only events at or after that time.
func (db *DB) ListAppEvents(ctx context.Context, name string, before *AppEventCursor, after time.Time, kinds []string, limit int) ([]AppEvent, error) {
	if limit <= 0 {
		limit = defaultAppEventListLimit
	}
	query := `SELECT id, app_name, kind, actor, title, detail, keys, created_at FROM app_events WHERE app_name = ?`
	args := []any{name}
	if before != nil {
		ts := before.At.UTC().Format(appEventTimeFormat)
		query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, ts, ts, before.ID)
	}
	if !after.IsZero() {
		query += ` AND created_at >= ?`
		args = append(args, after.UTC().Format(appEventTimeFormat))
	}
	if len(kinds) > 0 {
		query += ` AND kind IN (SELECT value FROM json_each(?))`
		kindsJSON, err := json.Marshal(kinds)
		if err != nil {
			return nil, fmt.Errorf("store: marshal app event kinds: %w", err)
		}
		args = append(args, string(kindsJSON))
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := db.reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list app events for %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	out, err := scanAppEvents(rows)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListRecentAppEvents returns up to perApp newest events of one kind for each named app, newest first, in one statement.
func (db *DB) ListRecentAppEvents(ctx context.Context, names []string, kind string, perApp int) (map[string][]AppEvent, error) {
	if len(names) == 0 {
		return map[string][]AppEvent{}, nil
	}
	if perApp <= 0 {
		perApp = defaultAppEventListLimit
	}
	namesJSON, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: marshal app names: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, app_name, kind, actor, title, detail, keys, created_at FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY app_name ORDER BY created_at DESC, id DESC) AS rn
			FROM app_events WHERE kind = ? AND app_name IN (SELECT value FROM json_each(?))
		) WHERE rn <= ? ORDER BY app_name, created_at DESC, id DESC
	`, kind, string(namesJSON), perApp)
	if err != nil {
		return nil, fmt.Errorf("store: list recent app events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	events, err := scanAppEvents(rows)
	if err != nil {
		return nil, err
	}
	out := map[string][]AppEvent{}
	for _, e := range events {
		out[e.AppName] = append(out[e.AppName], e)
	}
	return out, nil
}

func scanAppEvents(rows *sql.Rows) ([]AppEvent, error) {
	var out []AppEvent
	for rows.Next() {
		var (
			e         AppEvent
			keysJSON  string
			createdAt string
		)
		if err := rows.Scan(&e.ID, &e.AppName, &e.Kind, &e.Actor, &e.Title, &e.Detail, &keysJSON, &createdAt); err != nil {
			return nil, fmt.Errorf("store: scan app event: %w", err)
		}
		if err := json.Unmarshal([]byte(keysJSON), &e.Keys); err != nil {
			return nil, fmt.Errorf("store: decode app event keys: %w", err)
		}
		t, err := time.Parse(appEventTimeFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("store: parse app event time %q: %w", createdAt, err)
		}
		e.CreatedAt = t
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate app events: %w", err)
	}
	return out, nil
}

// AppliedConfig is what a service's newest container was created with.
// EnvHashes maps app-owned env keys (literal and secret-backed) to short
// hashes of their values; Fields holds scalar settings such as port.
type AppliedConfig struct {
	ServiceName string
	Release     string
	EnvHashes   map[string]string
	Fields      map[string]string
	AppliedAt   time.Time
	// HeldUntil is when the held previous release is due for removal, zero
	// when none is held.
	HeldUntil time.Time
	// CopyHash is the settings hash of the released copy a container was recreated from, else empty. Never stored.
	CopyHash string
}

// SaveAppliedConfig replaces name's applied config snapshot.
func (db *DB) SaveAppliedConfig(ctx context.Context, c AppliedConfig) error {
	return saveAppliedConfig(ctx, db, c)
}

func saveAppliedConfig(ctx context.Context, db execContexter, c AppliedConfig) error {
	hashes, err := json.Marshal(nonNilMap(c.EnvHashes))
	if err != nil {
		return fmt.Errorf("store: marshal applied env hashes: %w", err)
	}
	fields, err := json.Marshal(nonNilMap(c.Fields))
	if err != nil {
		return fmt.Errorf("store: marshal applied fields: %w", err)
	}
	at := c.AppliedAt
	if at.IsZero() {
		at = time.Now()
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO applied_config (service_name, release, env_hashes, fields, applied_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (service_name) DO UPDATE SET
			release = excluded.release,
			env_hashes = excluded.env_hashes,
			fields = excluded.fields,
			applied_at = excluded.applied_at
	`, c.ServiceName, c.Release, string(hashes), string(fields), at.UTC().Format(appEventTimeFormat))
	if err != nil {
		return fmt.Errorf("store: save applied config for %q: %w", c.ServiceName, err)
	}
	return nil
}

// BackfillAppliedFields adds fields a snapshot of release does not have yet.
// Known values are never replaced, so a pending change stays pending. When the app was saved after the container went
// live, fields may name settings the container never got, so AppliedFieldUnknown is stored and they read as pending.
func (db *DB) BackfillAppliedFields(ctx context.Context, name, release string, fields map[string]string) error {
	for field, value := range fields {
		if _, err := db.ExecContext(ctx, `
			UPDATE applied_config SET fields = json_set(fields, '$.' || ?, CASE WHEN EXISTS (
				SELECT 1 FROM desired_services s WHERE s.name = applied_config.service_name
				AND julianday(s.updated_at) > julianday(applied_config.applied_at)) THEN ? ELSE ? END)
			WHERE service_name = ? AND release = ? AND json_type(fields, '$.' || ?) IS NULL
		`, field, AppliedFieldUnknown, value, name, release, field); err != nil {
			return fmt.Errorf("store: backfill applied field %q for %q: %w", field, name, err)
		}
	}
	return nil
}

// SetPreviousReleaseHeldUntil records when name's held previous release is
// due for removal; the zero time clears it.
func (db *DB) SetPreviousReleaseHeldUntil(ctx context.Context, name string, until time.Time) error {
	value := ""
	if !until.IsZero() {
		value = until.UTC().Format(appEventTimeFormat)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO applied_config (service_name, release, applied_at, held_until)
		VALUES (?, '', ?, ?)
		ON CONFLICT (service_name) DO UPDATE SET held_until = excluded.held_until
	`, name, time.Now().UTC().Format(appEventTimeFormat), value)
	if err != nil {
		return fmt.Errorf("store: set previous release hold for %q: %w", name, err)
	}
	return nil
}

// GetAppliedConfig returns name's snapshot, or nil when none was recorded
// (a container created before snapshots existed). A row that only carries a
// hold has an empty Release.
func (db *DB) GetAppliedConfig(ctx context.Context, name string) (*AppliedConfig, error) {
	var (
		c         AppliedConfig
		hashes    string
		fields    string
		appliedAt string
		heldUntil string
	)
	err := db.reader().QueryRowContext(ctx, `SELECT service_name, release, env_hashes, fields, applied_at, held_until FROM applied_config WHERE service_name = ?`, name).
		Scan(&c.ServiceName, &c.Release, &hashes, &fields, &appliedAt, &heldUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get applied config for %q: %w", name, err)
	}
	if err := json.Unmarshal([]byte(hashes), &c.EnvHashes); err != nil {
		return nil, fmt.Errorf("store: decode applied env hashes: %w", err)
	}
	if err := json.Unmarshal([]byte(fields), &c.Fields); err != nil {
		return nil, fmt.Errorf("store: decode applied fields: %w", err)
	}
	t, err := time.Parse(appEventTimeFormat, appliedAt)
	if err != nil {
		return nil, fmt.Errorf("store: parse applied config time %q: %w", appliedAt, err)
	}
	c.AppliedAt = t
	if heldUntil != "" {
		if h, err := time.Parse(appEventTimeFormat, heldUntil); err == nil {
			c.HeldUntil = h
		}
	}
	return &c, nil
}

// DeleteAppTimelineData removes name's events and applied config.
func (db *DB) DeleteAppTimelineData(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_events WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete app events for %q: %w", name, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM applied_config WHERE service_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete applied config for %q: %w", name, err)
	}
	return db.DeleteReleasedSettings(ctx, name)
}
