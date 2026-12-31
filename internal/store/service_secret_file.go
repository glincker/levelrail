package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// ErrNotSecretEnv means the key is not one of the app's secret or Vault variables.
var ErrNotSecretEnv = errors.New("store: variable is not a secret of this app")

// SetServiceSecretFileEnv turns file delivery for one secret variable on or
// off and reports whether it changed. SaveDesiredService never overwrites it.
func (db *DB) SetServiceSecretFileEnv(ctx context.Context, name, key string, on bool) (bool, error) {
	// ref: 0b87df6f1570
	if on {
		if err := checkEnvKeys(key); err != nil {
			return false, err
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("store: set secret file env for %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()

	var secretRaw, vaultRaw, filesRaw string
	err = tx.QueryRowContext(ctx, `SELECT secret_env, vault_env, secret_file_env FROM desired_services WHERE name = ?`, name).Scan(&secretRaw, &vaultRaw, &filesRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrServiceNotFound
	}
	if err != nil {
		return false, fmt.Errorf("store: set secret file env for %q: load: %w", name, err)
	}
	var keys []string
	if err := decodeJSONCol(filesRaw, &keys); err != nil {
		return false, fmt.Errorf("store: set secret file env for %q: decode: %w", name, err)
	}
	if slices.Contains(keys, key) == on {
		return false, nil
	}
	if on {
		refs, err := unmarshalSecretEnv(secretRaw)
		if err != nil {
			return false, fmt.Errorf("store: set secret file env for %q: decode secret env: %w", name, err)
		}
		vault := map[string]json.RawMessage{}
		if err := decodeJSONCol(vaultRaw, &vault); err != nil {
			return false, fmt.Errorf("store: set secret file env for %q: decode vault env: %w", name, err)
		}
		_, isVault := vault[key]
		if !isVault && !slices.ContainsFunc(refs, func(r SecretEnvRef) bool { return r.Name == key }) {
			return false, ErrNotSecretEnv
		}
		keys = append(keys, key)
		slices.Sort(keys)
	} else {
		keys = slices.DeleteFunc(keys, func(k string) bool { return k == key })
	}

	out, err := json.Marshal(nonNilSlice(keys))
	if err != nil {
		return false, fmt.Errorf("store: set secret file env for %q: marshal: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desired_services SET secret_file_env = ?, env_version = env_version + 1, env_dirty = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, string(out), name); err != nil {
		return false, fmt.Errorf("store: set secret file env for %q: update: %w", name, err)
	}
	if err := recordAppChange(ctx, tx, name); err != nil {
		return false, fmt.Errorf("store: set secret file env for %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("store: set secret file env for %q: commit: %w", name, err)
	}
	return true, nil
}

// txRenameSecretFileEnv keeps file delivery on a variable that is renamed, so
// its value does not return to the environment under the new name.
func txRenameSecretFileEnv(ctx context.Context, conn *sql.Conn, name string, rename map[string]string) error {
	if len(rename) == 0 {
		return nil
	}
	var raw string
	if err := conn.QueryRowContext(ctx, `SELECT secret_file_env FROM desired_services WHERE name = ?`, name).Scan(&raw); err != nil {
		return fmt.Errorf("read secret_file_env: %w", err)
	}
	var keys []string
	if err := decodeJSONCol(raw, &keys); err != nil {
		return fmt.Errorf("decode secret_file_env: %w", err)
	}
	next := make([]string, len(keys))
	for i, k := range keys {
		if to, ok := rename[k]; ok {
			k = to
		}
		next[i] = k
	}
	if slices.Equal(keys, next) {
		return nil
	}
	slices.Sort(next)
	out, err := json.Marshal(slices.Compact(next))
	if err != nil {
		return fmt.Errorf("marshal secret_file_env: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE desired_services SET secret_file_env = ? WHERE name = ?`, string(out), name); err != nil {
		return fmt.Errorf("write secret_file_env: %w", err)
	}
	return nil
}
