package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// envContractLocks serialises contract writes per app so a merge cannot
// overwrite a concurrent replace between its read and its write.
var envContractLocks sync.Map

func lockEnvContract(app string) func() {
	m, _ := envContractLocks.LoadOrStore(app, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Env contract rule sources.
const (
	EnvContractSourceManual   = "manual"
	EnvContractSourceTemplate = "template"
	EnvContractSourceImport   = "import"
)

// ErrEnvContractInvalid marks a rule the store refuses to keep.
var ErrEnvContractInvalid = errors.New("store: invalid env contract rule")

// EnvContractRule is one required-key declaration. It never holds a value.
type EnvContractRule struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
	Format   string `json:"format"`
	Secret   bool   `json:"secret"`
	Source   string `json:"source"`
}

// ListEnvContract returns the app instance's rules sorted by key.
func (db *DB) ListEnvContract(ctx context.Context, app string) ([]EnvContractRule, error) {
	epoch, err := db.GetAppCacheEpoch(ctx, app)
	if err != nil {
		return nil, err
	}
	out := []EnvContractRule{}
	if epoch == "" {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT key, required, format, secret, source FROM app_env_contract WHERE app = ? AND epoch = ? ORDER BY key`, app, epoch)
	if err != nil {
		return nil, fmt.Errorf("store: list env contract for %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r EnvContractRule
		if err := rows.Scan(&r.Key, &r.Required, &r.Format, &r.Secret, &r.Source); err != nil {
			return nil, fmt.Errorf("store: scan env contract row: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReplaceEnvContract swaps the app's whole contract for rules in one transaction.
func (db *DB) ReplaceEnvContract(ctx context.Context, app string, rules []EnvContractRule) error {
	defer lockEnvContract(app)()
	return db.replaceEnvContractLocked(ctx, app, rules)
}

func (db *DB) replaceEnvContractLocked(ctx context.Context, app string, rules []EnvContractRule) error {
	seen := map[string]bool{}
	for _, r := range rules {
		if seen[r.Key] {
			return fmt.Errorf("%w: duplicate key %q", ErrEnvContractInvalid, r.Key)
		}
		seen[r.Key] = true
		// Same unusable-name test as envrules.ValidateKeys, repeated here to keep envrules out of the store's dependencies.
		if r.Key == "" || strings.ContainsAny(r.Key, "=\x00") {
			return fmt.Errorf("%w: env keys must be non-empty and contain no = or NUL", ErrEnvContractInvalid)
		}
	}
	epoch, err := db.EnsureAppCacheEpoch(ctx, app)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: replace env contract for %q: %w", app, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_env_contract WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: clear env contract for %q: %w", app, err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, r := range rules {
		src := r.Source
		if src == "" {
			src = EnvContractSourceManual
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_env_contract (app, epoch, key, required, format, secret, source, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			app, epoch, r.Key, r.Required, strings.TrimSpace(r.Format), r.Secret, src, now); err != nil {
			return fmt.Errorf("store: insert env contract rule for %q: %w", app, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit env contract for %q: %w", app, err)
	}
	return nil
}

// MergeEnvContract adds rules whose key is not declared yet, never changing an existing rule.
func (db *DB) MergeEnvContract(ctx context.Context, app string, rules []EnvContractRule) error {
	defer lockEnvContract(app)()
	cur, err := db.ListEnvContract(ctx, app)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, r := range cur {
		have[r.Key] = true
	}
	added := false
	for _, r := range rules {
		if !have[r.Key] {
			cur = append(cur, r)
			have[r.Key] = true
			added = true
		}
	}
	if !added {
		return nil
	}
	return db.replaceEnvContractLocked(ctx, app, cur)
}

// DeleteAppEnvContract drops every rule of the app, for the app delete path.
func (db *DB) DeleteAppEnvContract(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_env_contract WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: delete env contract for %q: %w", app, err)
	}
	return nil
}
