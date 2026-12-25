package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Kinds of shared scope a secret can move to.
const (
	SharedSecretProject     = "project"
	SharedSecretEnvironment = "environment"
)

// Why one app keeps its own copy of a secret.
const (
	SecretShareNotStored   = "not_stored"
	SecretShareRequired    = "required"
	SecretSharePlainCopy   = "plain_copy"
	SecretShareLocked      = "locked"
	SecretShareBuildTime   = "build_time"
	SecretShareExpiry      = "expiry"
	SecretShareRotation    = "rotation_rule"
	SecretShareBroker      = "broker_route"
	SecretShareOverridden  = "preview_value"
	SecretShareNoPreview   = "preview_excluded"
	SecretShareTaskHeader  = "schedule_header"
	SecretSharePendingOpen = "pending_unclear"
)

// ErrSharedKeyTaken is returned when the shared scope already has the key.
var ErrSharedKeyTaken = errors.New("store: shared key already exists")

// ErrSecretShareChanged is returned when something the move relies on changed since it was read.
var ErrSecretShareChanged = errors.New("store: secret changed during the move")

// SecretShareBlockedError names why the copy stays with the app.
type SecretShareBlockedError struct{ Reason string }

func (e *SecretShareBlockedError) Error() string {
	// ref: b10d1426edcc
	return "store: secret cannot move to a shared secret: " + e.Reason
}

// SecretShareMove takes one app's copy away in favor of an equal shared secret.
type SecretShareMove struct {
	App, Key string
	// Source is the app's ciphertext the caller compared, SharedSource the shared one.
	Source, SharedSource []byte
	Kind, ScopeID        string
	// ProjectID and EnvironmentID are where the caller saw the app filed.
	ProjectID, EnvironmentID string
	// ValueHash is HashEnvValue of the current value, matched against the live snapshot.
	ValueHash string
	// LiveRelease is the release the app should run. A snapshot of another one means a rollout is open.
	LiveRelease string
	// Protected means the snapshot must also prove that the live app already runs this value.
	Protected bool
	// ReleasedFrom and ReleasedTo swap the sealed settings of the live release in the same transaction, when set.
	ReleasedFrom, ReleasedTo []byte
}

func sharedSecretNamespace(kind, id string) (string, error) {
	switch kind {
	case SharedSecretProject:
		return ProjectEnvSecretsKey(id), nil
	case SharedSecretEnvironment:
		return EnvironmentEnvSecretsKey(id), nil
	}
	return "", fmt.Errorf("store: unknown shared secret scope %q", kind)
}

func (db *DB) immediateTx(ctx context.Context, fn func(conn *sql.Conn) error) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("conn: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(conn); err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		return err
	}
	// A caller that left must not turn a finished change into an unclear one.
	if _, err := conn.ExecContext(context.WithoutCancel(ctx), `COMMIT`); err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// CreateSharedSecret stores a sealed value and its marker together, only when
// the scope has no variable of that name yet.
func (db *DB) CreateSharedSecret(ctx context.Context, kind, id, key string, ciphertext []byte) error {
	if err := checkEnvKeys(key); err != nil {
		return err
	}
	ns, err := sharedSecretNamespace(kind, id)
	if err != nil {
		return err
	}
	insert := `INSERT INTO project_env_vars (project_id, key, value, is_secret, updated_at)
		VALUES (?, ?, '', 1, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')) ON CONFLICT (project_id, key) DO NOTHING`
	if kind == SharedSecretEnvironment {
		insert = `INSERT INTO environment_env_vars (environment_id, key, value, is_secret, updated_at)
			VALUES (?, ?, '', 1, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')) ON CONFLICT (environment_id, key) DO NOTHING`
	}
	err = db.immediateTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, insert, id, key)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrSharedKeyTaken
		}
		// A removed shared secret can leave its row behind, and with it an old lock or expiry date.
		if _, err := conn.ExecContext(ctx, `DELETE FROM service_secret_values WHERE service_name = ? AND env_key = ?`, ns, key); err != nil {
			return err
		}
		return saveSecretValue(ctx, conn, ns, key, ciphertext)
	})
	if err != nil {
		return fmt.Errorf("store: create shared secret %q in %s %q: %w", key, kind, id, err)
	}
	return nil
}

// DropSharedSecret takes back a shared secret nobody uses, unless its value changed since or
// one of holders lost its own copy meanwhile: then this may be the only one left.
func (db *DB) DropSharedSecret(ctx context.Context, kind, id, key string, ciphertext []byte, holders []string) error {
	ns, err := sharedSecretNamespace(kind, id)
	if err != nil {
		return err
	}
	drop := `DELETE FROM project_env_vars WHERE project_id = ? AND key = ? AND is_secret = 1`
	if kind == SharedSecretEnvironment {
		drop = `DELETE FROM environment_env_vars WHERE environment_id = ? AND key = ? AND is_secret = 1`
	}
	err = db.immediateTx(ctx, func(conn *sql.Conn) error {
		for _, app := range holders {
			var own int
			if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM service_secret_values WHERE service_name = ? AND env_key = ?`, app, key).Scan(&own); err != nil {
				return fmt.Errorf("check copy of %q: %w", app, err)
			}
			if own == 0 {
				return ErrSecretShareChanged
			}
		}
		res, err := conn.ExecContext(ctx, `DELETE FROM service_secret_values WHERE service_name = ? AND env_key = ? AND ciphertext = ?`, ns, key, ciphertext)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrSecretShareChanged
		}
		_, err = conn.ExecContext(ctx, drop, id, key)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: drop shared secret %q in %s %q: %w", key, kind, id, err)
	}
	return nil
}

// SecretShareBlock says why app must keep its own copy of key, or "".
func (db *DB) SecretShareBlock(ctx context.Context, app, key string) (string, error) {
	reason, err := secretShareBlock(ctx, db, app, key)
	if err != nil {
		return "", fmt.Errorf("store: secret share check for %q/%q: %w", app, key, err)
	}
	return reason, nil
}

func secretShareBlock(ctx context.Context, q resourceQuerier, app, key string) (string, error) {
	var locked, buildTime, expires bool
	err := q.QueryRowContext(ctx, `SELECT locked, build_time, expires_at IS NOT NULL FROM service_secret_values
		WHERE service_name = ? AND env_key = ?`, app, key).Scan(&locked, &buildTime, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return SecretShareNotStored, nil
	}
	if err != nil {
		return "", fmt.Errorf("read secret flags: %w", err)
	}
	var secretRaw string
	var plain, rotation, broker, overrides, excluded, headers int
	var unproven bool
	err = q.QueryRowContext(ctx, `SELECT s.secret_env,
		(SELECT count(*) FROM json_each(COALESCE(NULLIF(s.env, ''), '{}')) AS j WHERE j.key = ?2)
			+ (SELECT count(*) FROM json_each(COALESCE(NULLIF(s.vault_env, ''), '{}')) AS j WHERE j.key = ?2)
			+ (SELECT count(*) FROM json_each(COALESCE(NULLIF(s.database_env, ''), '{}')) AS j WHERE j.key = ?2),
		(SELECT count(*) FROM secret_rotation_policies WHERE service_name = ?1 AND env_key = ?2),
		(SELECT count(*) FROM app_credential_brokers WHERE app = ?1 AND (secret_name = ?2 OR key_env = ?2 OR base_url_env = ?2)),
		(SELECT count(*) FROM service_branch_env_overrides WHERE service_name = ?1 AND key = ?2)
			+ (SELECT count(*) FROM preview_pr_env_overrides WHERE service_name = ?1 AND key = ?2)
			+ (SELECT count(*) FROM json_each(COALESCE(NULLIF(s.preview_env_overrides, ''), '{}')) AS j WHERE j.key = ?2),
		(SELECT count(*) FROM preview_env_excludes WHERE service_name = ?1 AND key = ?2),
		(SELECT count(*) FROM scheduled_task_http AS h JOIN scheduled_tasks AS t ON t.id = h.task_id,
			json_each(COALESCE(NULLIF(h.headers, ''), '[]')) AS j
			WHERE t.service_name = ?1 AND json_extract(j.value, '$.secretRef') = ?2),
		EXISTS (SELECT 1 FROM released_settings AS r WHERE r.service_name = ?1 AND (r.state = 'candidate'
			OR (r.superseded = 1 AND r.image = s.image AND r.restart_nonce = s.restart_nonce)))
		FROM desired_services AS s WHERE s.name = ?1`, app, key).
		Scan(&secretRaw, &plain, &rotation, &broker, &overrides, &excluded, &headers, &unproven)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrServiceNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read uses: %w", err)
	}
	refs, err := unmarshalSecretEnv(secretRaw)
	if err != nil {
		return "", fmt.Errorf("decode secret_env: %w", err)
	}
	i := slices.IndexFunc(refs, func(r SecretEnvRef) bool { return r.Name == key })
	switch {
	case i < 0:
		return SecretShareNotStored, nil
	case locked:
		return SecretShareLocked, nil
	case refs[i].Required:
		return SecretShareRequired, nil
	case plain > 0:
		return SecretSharePlainCopy, nil
	case buildTime:
		return SecretShareBuildTime, nil
	case expires:
		return SecretShareExpiry, nil
	case rotation > 0:
		return SecretShareRotation, nil
	case broker > 0:
		return SecretShareBroker, nil
	case overrides > 0:
		return SecretShareOverridden, nil
	case excluded > 0:
		return SecretShareNoPreview, nil
	case headers > 0:
		return SecretShareTaskHeader, nil
	case unproven:
		// A container is starting on settings read before the move, and its hashes come back once it is live.
		return SecretSharePendingOpen, nil
	}
	return "", nil
}

// MoveSecretToShared removes the app's copy in one transaction, after checking
// there that both values, the app's place and every block still are as read.
// It never sets env_dirty: the app gets the same value from the shared secret.
func (db *DB) MoveSecretToShared(ctx context.Context, m SecretShareMove) error {
	ns, err := sharedSecretNamespace(m.Kind, m.ScopeID)
	if err != nil {
		return err
	}
	err = db.immediateTx(ctx, func(conn *sql.Conn) error {
		reason, err := secretShareBlock(ctx, conn, m.App, m.Key)
		if err != nil {
			return err
		}
		if reason != "" {
			return &SecretShareBlockedError{Reason: reason}
		}
		if err := txSharedCopyStands(ctx, conn, m, ns); err != nil {
			return err
		}
		if err := txForgetAppliedSecret(ctx, conn, m); err != nil {
			return err
		}
		if m.ReleasedTo != nil {
			res, err := conn.ExecContext(ctx, `UPDATE released_settings SET sealed = ? WHERE service_name = ? AND state = 'live' AND sealed = ?`, m.ReleasedTo, m.App, m.ReleasedFrom)
			if err != nil {
				return fmt.Errorf("write released settings: %w", err)
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return errors.Join(ErrReleasedSettingsChanged, err)
			}
		}
		var raw string
		if err := conn.QueryRowContext(ctx, `SELECT secret_env FROM desired_services WHERE name = ?`, m.App).Scan(&raw); err != nil {
			return fmt.Errorf("read secret_env: %w", err)
		}
		refs, err := unmarshalSecretEnv(raw)
		if err != nil {
			return fmt.Errorf("decode secret_env: %w", err)
		}
		refs = slices.DeleteFunc(refs, func(r SecretEnvRef) bool { return r.Name == m.Key })
		next, err := json.Marshal(nonNilSecretEnv(refs))
		if err != nil {
			return fmt.Errorf("encode secret_env: %w", err)
		}
		if _, err := conn.ExecContext(ctx, `UPDATE desired_services SET secret_env = ?, env_version = env_version + 1,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, string(next), m.App); err != nil {
			return fmt.Errorf("write secret_env: %w", err)
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM service_secret_values WHERE service_name = ? AND env_key = ?`, m.App, m.Key); err != nil {
			return fmt.Errorf("delete copy: %w", err)
		}
		if err := dropVariableNotes(ctx, conn, m.App, m.Key); err != nil {
			return err
		}
		return recordAppChange(ctx, conn, m.App)
	})
	if err != nil {
		return fmt.Errorf("store: move secret %q of %q: %w", m.Key, m.App, err)
	}
	return nil
}

// txSharedCopyStands checks that the app would really get the compared value from the shared scope.
func txSharedCopyStands(ctx context.Context, conn *sql.Conn, m SecretShareMove, ns string) error {
	var own, shared []byte
	var project, environment string
	var marked, closer int
	err := conn.QueryRowContext(ctx, `SELECT COALESCE(s.project_id, ''), COALESCE(s.environment_id, ''),
		(SELECT ciphertext FROM service_secret_values WHERE service_name = ?1 AND env_key = ?2),
		(SELECT ciphertext FROM service_secret_values WHERE service_name = ?3 AND env_key = ?2),
		CASE WHEN ?4 = 'environment'
			THEN (SELECT count(*) FROM environment_env_vars WHERE environment_id = ?5 AND key = ?2 AND is_secret = 1)
			ELSE (SELECT count(*) FROM project_env_vars WHERE project_id = ?5 AND key = ?2 AND is_secret = 1) END,
		CASE WHEN ?4 = 'environment' THEN 0
			ELSE (SELECT count(*) FROM environment_env_vars WHERE environment_id = s.environment_id AND key = ?2) END
		FROM desired_services AS s WHERE s.name = ?1`, m.App, m.Key, ns, m.Kind, m.ScopeID).
		Scan(&project, &environment, &own, &shared, &marked, &closer)
	if err != nil {
		return fmt.Errorf("read both copies: %w", err)
	}
	inScope := (m.Kind == SharedSecretProject && project == m.ScopeID) || (m.Kind == SharedSecretEnvironment && environment == m.ScopeID)
	if !inScope || project != m.ProjectID || environment != m.EnvironmentID || marked == 0 || closer > 0 ||
		len(m.Source) == 0 || len(m.SharedSource) == 0 || !bytes.Equal(own, m.Source) || !bytes.Equal(shared, m.SharedSource) {
		return ErrSecretShareChanged
	}
	return nil
}

// txForgetAppliedSecret takes the key out of the live snapshot when the running
// app already has this value, so the move does not read as a pending change. A
// snapshot with another value is left alone: that change is still pending.
func txForgetAppliedSecret(ctx context.Context, conn *sql.Conn, m SecretShareMove) error {
	open := &SecretShareBlockedError{Reason: SecretSharePendingOpen}
	unproven := func() error {
		if m.Protected {
			return open
		}
		return nil
	}
	var release, hashesRaw, fieldsRaw string
	err := conn.QueryRowContext(ctx, `SELECT release, env_hashes, fields FROM applied_config WHERE service_name = ?`, m.App).
		Scan(&release, &hashesRaw, &fieldsRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return unproven()
	}
	if err != nil {
		return fmt.Errorf("read live snapshot: %w", err)
	}
	if release != m.LiveRelease {
		return open
	}
	hashes, fields := map[string]string{}, map[string]string{}
	if err := json.Unmarshal([]byte(hashesRaw), &hashes); err != nil {
		return fmt.Errorf("decode live snapshot: %w", err)
	}
	if err := json.Unmarshal([]byte(fieldsRaw), &fields); err != nil {
		return fmt.Errorf("decode live snapshot fields: %w", err)
	}
	if hashes[m.Key] == "" || hashes[m.Key] != m.ValueHash {
		return unproven()
	}
	delete(hashes, m.Key)
	if listed, ok := fields[AppliedFieldSecretKeys]; ok {
		keys := slices.DeleteFunc(strings.Split(listed, ","), func(k string) bool { return k == m.Key })
		fields[AppliedFieldSecretKeys] = strings.Join(keys, ",")
	}
	nextHashes, err := json.Marshal(hashes)
	if err != nil {
		return fmt.Errorf("encode live snapshot: %w", err)
	}
	nextFields, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("encode live snapshot fields: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE applied_config SET env_hashes = ?, fields = ? WHERE service_name = ?`,
		string(nextHashes), string(nextFields), m.App); err != nil {
		return fmt.Errorf("write live snapshot: %w", err)
	}
	// Without this the released settings, once unreadable, would look different from the saved ones.
	hash := ReleasedSettingsHash(AppliedConfig{ServiceName: m.App, EnvHashes: hashes, Fields: fields})
	if _, err := conn.ExecContext(ctx, `UPDATE released_settings SET settings_hash = ?1
		WHERE service_name = ?2 AND state = 'live' AND superseded = 0 AND EXISTS (
			SELECT 1 FROM desired_services d WHERE d.name = ?2 AND d.image = released_settings.image
			AND d.restart_nonce = released_settings.restart_nonce)`, hash, m.App); err != nil {
		return fmt.Errorf("write released settings hash: %w", err)
	}
	return nil
}

// ReplaceSecretValueIf swaps an app secret only while it still holds the
// ciphertext the caller read and is not locked. It reports whether it did.
func (db *DB) ReplaceSecretValueIf(ctx context.Context, app, key string, old, next []byte) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE service_secret_values SET ciphertext = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ? AND env_key = ? AND ciphertext = ? AND locked = 0
			AND NOT EXISTS (SELECT 1 FROM secret_rotation_policies WHERE service_name = ?2 AND env_key = ?3)`, next, app, key, old)
	if err != nil {
		return false, fmt.Errorf("store: replace secret %q/%q: %w", app, key, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: replace secret %q/%q: rows affected: %w", app, key, err)
	}
	return n > 0, nil
}

// SecretReplaceBlock says why the value of key may not be replaced in app, or "".
func (db *DB) SecretReplaceBlock(ctx context.Context, app, key string) (string, error) {
	var locked bool
	var rules int
	err := db.QueryRowContext(ctx, `SELECT locked, (SELECT count(*) FROM secret_rotation_policies WHERE service_name = ?1 AND env_key = ?2)
		FROM service_secret_values WHERE service_name = ?1 AND env_key = ?2`, app, key).Scan(&locked, &rules)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return SecretShareNotStored, nil
	case err != nil:
		return "", fmt.Errorf("store: secret replace check for %q/%q: %w", app, key, err)
	case locked:
		return SecretShareLocked, nil
	case rules > 0:
		return SecretShareRotation, nil
	}
	return "", nil
}
