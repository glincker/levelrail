package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrEnvRenameRotating is returned when a rotation of the secret is unfinished or its previous value is still kept.
var ErrEnvRenameRotating = errors.New("store: secret has a rotation in progress or a grace window open")

// ErrEnvRenameOverridden is returned when a preview, branch or pull request value is still set under the old name.
var ErrEnvRenameOverridden = errors.New("store: variable has preview values")

// ErrEnvRenameBrokered is returned when a credential broker route uses the old or the new name.
var ErrEnvRenameBrokered = errors.New("store: variable is used by a credential broker route")

// ErrEnvRenameTargetStored is returned when a secret value is already stored under the new name.
var ErrEnvRenameTargetStored = errors.New("store: a secret value is stored under the new name")

// ErrEnvRenameSourceChanged is returned when the secret changed after its value was read for the rename.
var ErrEnvRenameSourceChanged = errors.New("store: secret changed during the rename")

// txCheckRenames refuses a rename that would expose a brokered key, replace a
// stored secret or move an outdated value. It also runs for a dry run.
func txCheckRenames(ctx context.Context, conn *sql.Conn, name string, plan EnvPlan) error {
	for from, to := range plan.Rename {
		var routes int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM app_credential_brokers
			WHERE app = ?1 AND (secret_name IN (?2, ?3) OR key_env IN (?2, ?3) OR base_url_env IN (?2, ?3))`,
			name, from, to).Scan(&routes); err != nil {
			return fmt.Errorf("read broker routes: %w", err)
		}
		if routes > 0 {
			return fmt.Errorf("%w: %s", ErrEnvRenameBrokered, from)
		}
		rotating, err := txRenameRotating(ctx, conn, name, from)
		if err != nil {
			return err
		}
		if rotating {
			return fmt.Errorf("%w: %s", ErrEnvRenameRotating, from)
		}
		held, _, err := txSecretLocked(ctx, conn, name, to)
		if err != nil {
			return fmt.Errorf("read new name: %w", err)
		}
		if held {
			return fmt.Errorf("%w: %s", ErrEnvRenameTargetStored, to)
		}
		if _, secret := plan.SecretSet[to]; !secret {
			continue
		}
		var current []byte
		err = conn.QueryRowContext(ctx, `SELECT ciphertext FROM service_secret_values WHERE service_name = ? AND env_key = ?`, name, from).Scan(&current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read renamed secret: %w", err)
		}
		if err != nil || !bytes.Equal(current, plan.RenameSource[from]) {
			return fmt.Errorf("%w: %s", ErrEnvRenameSourceChanged, from)
		}
	}
	return nil
}

// rotationGraceSuffix names the copy a rotation keeps, as envrules.PreviousSuffix does.
const rotationGraceSuffix = "_PREVIOUS"

// txRenameRotating reports a rotation that still tracks key by name: one in
// progress, one with its grace window open, or one whose grace copy is key.
func txRenameRotating(ctx context.Context, conn *sql.Conn, name, key string) (bool, error) {
	var n int
	err := conn.QueryRowContext(ctx, `SELECT count(*) FROM secret_rotation_policies
		WHERE service_name = ?1 AND ((env_key = ?2 AND (state = ?3 OR previous_expires_at <> ''))
			OR (env_key || ?4 = ?2 AND previous_expires_at <> ''))`,
		name, key, SecretRotationPending, rotationGraceSuffix).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("read rotation policy: %w", err)
	}
	return n > 0, nil
}

// txRenameOverridden reports a preview value under key. A rename would leave
// it behind, and previews would then receive the real value instead.
func txRenameOverridden(ctx context.Context, conn *sql.Conn, name, key string) (bool, error) {
	var n int
	err := conn.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM service_branch_env_overrides WHERE service_name = ?1 AND key = ?2) +
		(SELECT count(*) FROM preview_pr_env_overrides WHERE service_name = ?1 AND key = ?2) +
		(SELECT count(*) FROM desired_services, json_each(CASE WHEN preview_env_overrides = '' THEN '{}' ELSE preview_env_overrides END) AS j WHERE name = ?1 AND j.key = ?2)`,
		name, key).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("read preview values: %w", err)
	}
	return n > 0, nil
}

// txCarryRenames moves the state kept beside each renamed key, so a rename
// never unlocks, unmasks or exposes a value to previews. It runs after the new
// secret rows are written and before the old ones are deleted.
func txCarryRenames(ctx context.Context, conn *sql.Conn, name string, plan EnvPlan) error {
	if len(plan.Rename) == 0 {
		return nil
	}
	for from, to := range plan.Rename {
		overridden, err := txRenameOverridden(ctx, conn, name, from)
		if err != nil {
			return err
		}
		if overridden {
			return fmt.Errorf("%w: %s", ErrEnvRenameOverridden, from)
		}
		if _, err := conn.ExecContext(ctx, `
			UPDATE service_secret_values AS n SET locked = o.locked, build_time = o.build_time, expires_at = o.expires_at, updated_at = o.updated_at
			FROM service_secret_values AS o
			WHERE n.service_name = ? AND n.env_key = ? AND o.service_name = n.service_name AND o.env_key = ?`, name, to, from); err != nil {
			return fmt.Errorf("carry secret flags: %w", err)
		}
		for _, q := range []string{
			`DELETE FROM secret_rotation_policies WHERE service_name = ?1 AND env_key = ?3 AND ?2 <> ''`,
			`UPDATE secret_rotation_policies SET env_key = ?3 WHERE service_name = ?1 AND env_key = ?2`,
			`INSERT OR IGNORE INTO preview_env_excludes (service_name, key) SELECT service_name, ?3 FROM preview_env_excludes WHERE service_name = ?1 AND key = ?2`,
			`DELETE FROM preview_env_excludes WHERE service_name = ?1 AND key = ?2 AND ?3 <> ''`,
			`UPDATE OR REPLACE app_variable_notes SET key = ?3 WHERE app_name = ?1 AND key = ?2`,
		} {
			if _, err := conn.ExecContext(ctx, q, name, from, to); err != nil {
				return fmt.Errorf("carry key settings: %w", err)
			}
		}
	}
	return txCarrySensitivity(ctx, conn, name, plan)
}

func txCarrySensitivity(ctx context.Context, conn *sql.Conn, name string, plan EnvPlan) error {
	raw := ""
	err := conn.QueryRowContext(ctx, `SELECT sensitive_overrides FROM app_env_settings WHERE app_name = ?`, name).Scan(&raw)
	missing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !missing {
		return fmt.Errorf("read sensitivity: %w", err)
	}
	if missing && len(plan.Sensitive) == 0 {
		return nil
	}
	overrides := map[string]bool{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &overrides); err != nil {
			return fmt.Errorf("decode sensitivity: %w", err)
		}
	}
	if overrides == nil {
		overrides = map[string]bool{}
	}
	for from, to := range plan.Rename {
		// A true mark outlives the rename: older revisions still hold the value under that name.
		for _, k := range []string{from, to} {
			if !overrides[k] {
				delete(overrides, k)
			}
		}
		if v, ok := plan.Sensitive[to]; ok && !overrides[to] {
			overrides[to] = v
		}
	}
	out, err := json.Marshal(overrides)
	if err != nil {
		return fmt.Errorf("encode sensitivity: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO app_env_settings (app_name, sensitive_overrides, secrets_write_only, updated_at) VALUES (?, ?, 0, ?)
		ON CONFLICT (app_name) DO UPDATE SET sensitive_overrides = excluded.sensitive_overrides, updated_at = excluded.updated_at`,
		name, string(out), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("save sensitivity: %w", err)
	}
	return nil
}
