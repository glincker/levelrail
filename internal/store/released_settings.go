package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
)

// ReleasedSettingsKey is the slot name the sealed copy is bound to. No env key or file slot can carry it.
const ReleasedSettingsKey = "__released:settings"

// ErrReleasedSettingsChanged is returned when the copy moved on while it was being edited.
var ErrReleasedSettingsChanged = errors.New("store: released settings changed meanwhile")

// ErrReleasedSettingsUnreadable is returned when a copy exists and no key opens it, unlike a failed read of the row.
var ErrReleasedSettingsUnreadable = errors.New("store: released settings cannot be read")

// ReleasedSettingsLost replaces a copy no key opens any more. It never decrypts, so the app still fails closed.
var ReleasedSettingsLost = []byte{0}

// States of a copy: the release that is live, and a container that is not proven ready yet.
const (
	releasedLive      = "live"
	releasedCandidate = "candidate"
)

// Shared env tiers kept apart in a released copy, lowest precedence first.
const (
	ReleasedTierOrganization = "organization"
	ReleasedTierProject      = "project"
	ReleasedTierEnvironment  = "environment"
	ReleasedTierIntegrations = "integrations"
)

// ReleasedSettings is what a live release was created with, in plaintext. It is only ever stored sealed and must
// never reach a response, a log or an export. Credentials the platform manages are left out and resolved live.
type ReleasedSettings struct {
	Env       map[string]string      `json:"env,omitempty"`
	SecretEnv []SecretEnvRef         `json:"secret_env,omitempty"`
	VaultEnv  map[string]VaultEnvRef `json:"vault_env,omitempty"`
	// Secrets are the app's own stored values by slot: env secrets, secret files and prompted arguments.
	Secrets map[string]string `json:"secrets,omitempty"`
	// Unset names slots that had no value, so one set later stays pending.
	Unset []string `json:"unset,omitempty"`
	// Tiers are the shared variables by scope. TierSecrets names the keys whose values must be masked.
	Tiers       map[string]map[string]string `json:"tiers,omitempty"`
	TierSecrets []string                     `json:"tier_secrets,omitempty"`
	// Platform names the variables model and email attachments provided, never their values.
	Platform []string `json:"platform,omitempty"`

	DatabaseEnv        map[string]DatabaseEnvRef `json:"database_env,omitempty"`
	DatabaseAttachment *DatabaseAttachment       `json:"database_attachment,omitempty"`
	StorageTargetID    string                    `json:"storage_target_id,omitempty"`

	Port           int                  `json:"port"`
	HostPort       *int                 `json:"host_port,omitempty"`
	BindAddress    string               `json:"bind_address,omitempty"`
	PublishedPorts []PublishedPort      `json:"published_ports,omitempty"`
	Command        []string             `json:"command,omitempty"`
	Entrypoint     []string             `json:"entrypoint,omitempty"`
	User           string               `json:"user,omitempty"`
	WorkingDir     string               `json:"working_dir,omitempty"`
	Runtime        *spec.RuntimeOptions `json:"runtime,omitempty"`
	Labels         map[string]string    `json:"labels,omitempty"`
	Volumes        []ServiceVolume      `json:"volumes,omitempty"`
	BindMounts     []ServiceBindMount   `json:"bind_mounts,omitempty"`
	Files          []ServiceFile        `json:"files,omitempty"`
}

// ReleasedSettingsOf copies the settings svc's container is created with. The caller adds secrets and tiers.
func ReleasedSettingsOf(svc DesiredService) ReleasedSettings {
	// ref: 103ae765f9f2
	return ReleasedSettings{
		Env: maps.Clone(svc.Env), SecretEnv: slices.Clone(svc.SecretEnv), VaultEnv: maps.Clone(svc.VaultEnv),
		Secrets: map[string]string{}, Tiers: map[string]map[string]string{},
		DatabaseEnv: maps.Clone(svc.DatabaseEnv), DatabaseAttachment: svc.DatabaseAttachment, StorageTargetID: svc.StorageTargetID,
		Port: svc.Port, HostPort: svc.HostPort, BindAddress: svc.BindAddress, PublishedPorts: slices.Clone(svc.PublishedPorts),
		Command: slices.Clone(svc.Command), Entrypoint: slices.Clone(svc.Entrypoint), User: svc.User, WorkingDir: svc.WorkingDir,
		Runtime: svc.Runtime, Labels: maps.Clone(svc.Labels), Volumes: slices.Clone(svc.Volumes),
		BindMounts: slices.Clone(svc.BindMounts), Files: slices.Clone(svc.Files),
	}
}

// Overlay returns svc with the released settings in place of the saved ones. Grants, resources, health, replicas
// and placement stay live: they apply without a release.
func (s ReleasedSettings) Overlay(svc DesiredService) DesiredService {
	svc.Env, svc.SecretEnv, svc.VaultEnv = s.Env, s.SecretEnv, s.VaultEnv
	svc.DatabaseEnv, svc.DatabaseAttachment, svc.StorageTargetID = s.DatabaseEnv, s.DatabaseAttachment, s.StorageTargetID
	svc.Port, svc.HostPort, svc.BindAddress, svc.PublishedPorts = s.Port, s.HostPort, s.BindAddress, s.PublishedPorts
	svc.Command, svc.Entrypoint, svc.User, svc.WorkingDir = s.Command, s.Entrypoint, s.User, s.WorkingDir
	svc.Runtime, svc.Labels = s.Runtime, s.Labels
	svc.Volumes, svc.BindMounts, svc.Files = s.Volumes, s.BindMounts, s.Files
	return svc
}

// VolumeNames lists the volumes s mounts.
func (s ReleasedSettings) VolumeNames() []string {
	names := make([]string, 0, len(s.Volumes))
	for _, v := range s.Volumes {
		names = append(names, v.Name)
	}
	return names
}

// ReleasedRecord is the stored row of one released copy. Sealed is ciphertext.
type ReleasedRecord struct {
	ServiceName  string
	Release      string
	ReleaseKey   string
	RestartNonce string
	Image        string
	Port         int
	Volumes      []string
	SettingsHash string
	Sealed       []byte
	// Superseded marks a copy whose settings were replaced without changing the release's identity.
	Superseded bool
	ReleasedAt time.Time
}

// Matches reports whether svc still is the release r was taken from, so a new container for it is a recreate.
func (r ReleasedRecord) Matches(svc DesiredService) bool {
	return !r.Superseded && r.ServiceName == svc.Name && r.ReleaseKey == svc.ReleaseKey() && r.RestartNonce == svc.RestartNonce
}

// ReleasedSettingsHash is a short digest of an applied snapshot, enough to see a change and not to recover a value.
func ReleasedSettingsHash(c AppliedConfig) string {
	fields := maps.Clone(c.Fields)
	delete(fields, AppliedFieldSecretKeys)
	return shortJSONHash(struct {
		Name   string
		Env    map[string]string
		Fields map[string]string
	}{c.ServiceName, nonNilMap(c.EnvHashes), nonNilMap(fields)})
}

// EveryVolumeOf stands for all volumes of app where the list of one release cannot be read. No volume name has a "*".
func EveryVolumeOf(app string) string { return ServiceVolumeName(app, "*") }

// VolumeKeys returns the keys of set that cover the volume name: the name itself and EveryVolumeOf its app.
func VolumeKeys[V any](set map[string]V, name string) []string {
	var keys []string
	for k := range set {
		if prefix, all := strings.CutSuffix(k, "*"); k == name || (all && strings.HasPrefix(name, prefix)) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// VolumeListed reports whether set covers the volume name, see VolumeKeys.
func VolumeListed[V any](set map[string]V, name string) bool {
	_, ok := set[name]
	return ok || len(VolumeKeys(set, name)) > 0
}

// releasedVolumesOf decodes a stored volume list. A damaged one keeps every volume of its app and fails no other app.
func releasedVolumesOf(app, raw string) []string {
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil || names == nil {
		return []string{EveryVolumeOf(app)}
	}
	return names
}

const releasedColumns = `service_name, release, release_key, restart_nonce, image, port, volumes, settings_hash, sealed, superseded, released_at`

func scanReleased(scan func(dest ...any) error) (ReleasedRecord, error) {
	var (
		r           ReleasedRecord
		volumes, at string
	)
	if err := scan(&r.ServiceName, &r.Release, &r.ReleaseKey, &r.RestartNonce, &r.Image, &r.Port, &volumes, &r.SettingsHash, &r.Sealed, &r.Superseded, &at); err != nil {
		return r, err
	}
	r.Volumes = releasedVolumesOf(r.ServiceName, volumes)
	r.ReleasedAt = parseStoredTime(at)
	return r, nil
}

// GetReleasedRecord returns the copy of name's live release, or nil when none was taken. A candidate is not one.
func (db *DB) GetReleasedRecord(ctx context.Context, name string) (*ReleasedRecord, error) {
	return db.getReleased(ctx, name, releasedLive)
}

// GetReleasedCandidate returns the copy of a container of name that is not live yet, nil when there is none. It is
// only for keeping that copy up to date, never for a start.
func (db *DB) GetReleasedCandidate(ctx context.Context, name string) (*ReleasedRecord, error) {
	return db.getReleased(ctx, name, releasedCandidate)
}

func (db *DB) getReleased(ctx context.Context, name, state string) (*ReleasedRecord, error) {
	r, err := scanReleased(db.reader().QueryRowContext(ctx, `SELECT `+releasedColumns+` FROM released_settings WHERE service_name = ? AND state = ?`, name, state).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get released settings for %q: %w", name, err)
	}
	return &r, nil
}

// SaveReleasedCandidate keeps the sealed copy of a container that was created but is not proven ready, with the
// applied config that is recorded once it is. It replaces the copy of an earlier attempt.
func (db *DB) SaveReleasedCandidate(ctx context.Context, c AppliedConfig, r ReleasedRecord) error {
	hashes, err := json.Marshal(nonNilMap(c.EnvHashes))
	if err != nil {
		return fmt.Errorf("store: marshal released env hashes: %w", err)
	}
	fields, err := json.Marshal(nonNilMap(c.Fields))
	if err != nil {
		return fmt.Errorf("store: marshal released fields: %w", err)
	}
	volumes, err := json.Marshal(nonNilSlice(r.Volumes))
	if err != nil {
		return fmt.Errorf("store: marshal released volumes: %w", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT OR REPLACE INTO released_settings (state, service_name, release, release_key, restart_nonce, image, port, volumes, env_hashes, fields, settings_hash, sealed, superseded, released_at)
		VALUES ('candidate', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
	`, r.ServiceName, r.Release, r.ReleaseKey, r.RestartNonce, r.Image, r.Port, string(volumes), string(hashes), string(fields),
		r.SettingsHash, r.Sealed, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("store: save released candidate of %q: %w", r.ServiceName, err)
	}
	return nil
}

// DeleteReleasedCandidate drops the copy of name's unproven container.
func (db *DB) DeleteReleasedCandidate(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM released_settings WHERE service_name = ? AND state = 'candidate'`, name); err != nil {
		return fmt.Errorf("store: delete released candidate of %q: %w", name, err)
	}
	return nil
}

// PromoteReleased makes the candidate of release the live copy and records its applied config, at the time given. It
// reports false when there is no such candidate. An app that moved to another release meanwhile keeps its live copy.
func (db *DB) PromoteReleased(ctx context.Context, name, release string, at time.Time) (bool, error) {
	fail := func(err error) (bool, error) {
		return false, fmt.Errorf("store: promote released settings of %q: %w", name, err)
	}
	// Every ready pass asks, and nearly none has a candidate, so the write lock is only taken for one that does.
	var found bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM released_settings WHERE service_name = ? AND state = 'candidate' AND release = ?)`, name, release).Scan(&found); err != nil {
		return fail(err)
	}
	if !found {
		return false, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback() }()
	c := AppliedConfig{ServiceName: name, Release: release, AppliedAt: at}
	var hashes, fields string
	var current bool
	err = tx.QueryRowContext(ctx, `
		SELECT env_hashes, fields, EXISTS (SELECT 1 FROM desired_services d WHERE d.name = r.service_name AND d.image = r.image AND d.restart_nonce = r.restart_nonce)
		FROM released_settings r WHERE service_name = ? AND state = 'candidate' AND release = ?`, name, release).Scan(&hashes, &fields, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return fail(err)
	}
	if err := errors.Join(json.Unmarshal([]byte(hashes), &c.EnvHashes), json.Unmarshal([]byte(fields), &c.Fields)); err != nil {
		return fail(err)
	}
	if err := saveAppliedConfig(ctx, tx, c); err != nil {
		return false, err
	}
	if !current {
		if _, err := tx.ExecContext(ctx, `DELETE FROM released_settings WHERE service_name = ? AND state = 'candidate'`, name); err != nil {
			return fail(err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM released_settings WHERE service_name = ? AND state = 'live'`, name); err != nil {
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE released_settings SET state = 'live', released_at = ? WHERE service_name = ? AND state = 'candidate'`,
			at.UTC().Format(time.RFC3339Nano), name); err != nil {
			return fail(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return true, nil
}

// SaveRecreatedConfig records c, taken from a container recreated from name's live copy. A copy whose hash moved on
// since had a secret taken out, and the stored config already says so, while c still lists it.
func (db *DB) SaveRecreatedConfig(ctx context.Context, c AppliedConfig) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save recreated config of %q: %w", c.ServiceName, err)
	}
	defer func() { _ = tx.Rollback() }()
	var hash string
	err = tx.QueryRowContext(ctx, `SELECT settings_hash FROM released_settings WHERE service_name = ? AND state = 'live'`, c.ServiceName).Scan(&hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: save recreated config of %q: %w", c.ServiceName, err)
	}
	if err == nil && hash != c.CopyHash {
		return nil
	}
	if err := saveAppliedConfig(ctx, tx, c); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save recreated config of %q: %w", c.ServiceName, err)
	}
	return nil
}

// SupersedeReleased retires name's live copy because a container is about to be created from the saved settings under
// the same identity. Those settings then are applied, so the env latch goes with it.
func (db *DB) SupersedeReleased(ctx context.Context, name, nonce string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: supersede released settings of %q: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE released_settings SET superseded = 1 WHERE service_name = ? AND state = 'live' AND restart_nonce = ?`, name, nonce); err != nil {
		return fmt.Errorf("store: supersede released settings of %q: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desired_services SET env_dirty = 0 WHERE name = ? AND restart_nonce = ? AND env_dirty = 1`, name, nonce); err != nil {
		return fmt.Errorf("store: supersede released settings of %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: supersede released settings of %q: %w", name, err)
	}
	return nil
}

// KeepReleased takes back the superseded mark a deploy set, for one that changed nothing the copy holds.
func (db *DB) KeepReleased(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `
		UPDATE released_settings SET superseded = 0 WHERE service_name = ?1 AND state = 'live' AND EXISTS (
			SELECT 1 FROM desired_services d WHERE d.name = ?1 AND d.image = released_settings.image
			AND d.restart_nonce = released_settings.restart_nonce)`, name); err != nil {
		return fmt.Errorf("store: keep released settings of %q: %w", name, err)
	}
	return nil
}

// ReplaceReleasedSealed swaps the ciphertext of one of name's copies, guarded by the one it was read from.
func (db *DB) ReplaceReleasedSealed(ctx context.Context, name string, from, to []byte) error {
	res, err := db.ExecContext(ctx, `UPDATE released_settings SET sealed = ? WHERE service_name = ? AND sealed = ?`, to, name, from)
	if err != nil {
		return fmt.Errorf("store: replace released settings of %q: %w", name, err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.Join(ErrReleasedSettingsChanged, err)
	}
	return nil
}

// RetireReleased stops using one of name's copies that nobody can open, guarded by its ciphertext. It leaves the env
// latch alone: nothing was applied by it.
func (db *DB) RetireReleased(ctx context.Context, name string, sealed []byte) error {
	res, err := db.ExecContext(ctx, `UPDATE released_settings SET superseded = 1 WHERE service_name = ? AND sealed = ?`, name, sealed)
	if err != nil {
		return fmt.Errorf("store: retire released settings of %q: %w", name, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrReleasedSettingsChanged, err)
	}
	return nil
}

// DeleteReleasedSettings drops every copy of name.
func (db *DB) DeleteReleasedSettings(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM released_settings WHERE service_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete released settings of %q: %w", name, err)
	}
	return nil
}

// RestartServiceHeld is RestartService that moves the released copy along, so the new container is created from the
// copy and saved changes stay pending. clearLatch also clears the env latch, for a caller whose own edit set it and
// is in the copy already. It reports false, and restarts nothing, when no copy matches.
func (db *DB) RestartServiceHeld(ctx context.Context, name string, clearLatch bool) (bool, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return false, fmt.Errorf("store: restart service %q: generate nonce: %w", name, err)
	}
	nonce := hex.EncodeToString(buf)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("store: restart service %q: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE released_settings SET restart_nonce = ?1
		WHERE service_name = ?2 AND state = 'live' AND superseded = 0 AND EXISTS (
			SELECT 1 FROM desired_services d WHERE d.name = ?2 AND d.image = released_settings.image
			AND d.restart_nonce = released_settings.restart_nonce)`, nonce, name)
	if err != nil {
		return false, fmt.Errorf("store: restart service %q: move released settings: %w", name, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE desired_services SET restart_nonce = ?, env_dirty = CASE WHEN ? THEN 0 ELSE env_dirty END,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, nonce, clearLatch, name); err != nil {
		return false, fmt.Errorf("store: restart service %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("store: restart service %q: %w", name, err)
	}
	return true, db.noteAppChange(ctx, name)
}

// ReleasedPorts lists the live copies whose port differs from the saved one. The caller still checks Matches.
func (db *DB) ReleasedPorts(ctx context.Context) ([]ReleasedRecord, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+releasedColumns+` FROM released_settings WHERE state = 'live' AND superseded = 0 AND port <> 0
		AND port <> (SELECT d.port FROM desired_services d WHERE d.name = service_name)`)
	if err != nil {
		return nil, fmt.Errorf("store: list released ports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ReleasedRecord
	for rows.Next() {
		r, err := scanReleased(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan released port: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list released ports: %w", err)
	}
	return out, nil
}

// ReleasedVolumes lists the volumes every kept copy mounts, by service. It opens no copy, so a volume of one that
// cannot be decrypted is still known to be in use. A damaged list reads as EveryVolumeOf, so look names up with
// VolumeListed.
func (db *DB) ReleasedVolumes(ctx context.Context) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT r.service_name, r.volumes, COALESCE(d.app_id, '') FROM released_settings r
		LEFT JOIN desired_services d ON d.name = r.service_name ORDER BY r.service_name, r.state`)
	if err != nil {
		return nil, fmt.Errorf("store: list released volumes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var name, volumes, appID string
		if err := rows.Scan(&name, &volumes, &appID); err != nil {
			return nil, fmt.Errorf("store: scan released volumes: %w", err)
		}
		names := releasedVolumesOf(name, volumes)
		if appID != "" && slices.Contains(names, EveryVolumeOf(name)) {
			// A compose service can mount a volume of another one, and all are named after the app.
			names = append(names, EveryVolumeOf(appID))
		}
		for _, v := range names {
			if !slices.Contains(out[name], v) {
				out[name] = append(out[name], v)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list released volumes: %w", err)
	}
	return out, nil
}

// clearEnvDirtyOnStart clears the latch for a start that applies the saved settings. While a copy matches, the
// container decides that: SupersedeReleased clears it when one is created from the saved settings after all.
const clearEnvDirtyOnStart = `UPDATE desired_services SET env_dirty = 0 WHERE name = ? AND env_dirty = 1 AND NOT EXISTS (
	SELECT 1 FROM released_settings r WHERE r.service_name = desired_services.name AND r.state = 'live' AND r.superseded = 0
	AND r.image = desired_services.image AND r.restart_nonce = desired_services.restart_nonce)`
