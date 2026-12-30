package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrPolicyExceptionNotFound is returned when no exception has the id.
var ErrPolicyExceptionNotFound = errors.New("store: policy exception not found")

// PolicyException is one row of policy_exceptions.
type PolicyException struct {
	ID        int64
	App       string
	Rule      string
	Reason    string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// AddPolicyException inserts e and returns it with its id.
func (db *DB) AddPolicyException(ctx context.Context, e PolicyException) (PolicyException, error) {
	// ref: 48eda1e2cd37
	res, err := db.ExecContext(ctx, `INSERT INTO policy_exceptions (app_name, rule, reason, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		e.App, e.Rule, e.Reason, e.CreatedBy, e.CreatedAt.UTC().Format(time.RFC3339Nano), e.ExpiresAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return e, fmt.Errorf("store: add policy exception: %w", err)
	}
	if e.ID, err = res.LastInsertId(); err != nil {
		return e, fmt.Errorf("store: add policy exception: %w", err)
	}
	return e, nil
}

// ListPolicyExceptions returns the exceptions of app, or all when app is "",
// ended ones included.
func (db *DB) ListPolicyExceptions(ctx context.Context, app string) ([]PolicyException, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, app_name, rule, reason, created_by, created_at, expires_at
		FROM policy_exceptions WHERE ? = '' OR app_name = ? ORDER BY id`, app, app)
	if err != nil {
		return nil, fmt.Errorf("store: list policy exceptions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []PolicyException{}
	for rows.Next() {
		var e PolicyException
		var created, expires string
		if err := rows.Scan(&e.ID, &e.App, &e.Rule, &e.Reason, &e.CreatedBy, &created, &expires); err != nil {
			return nil, fmt.Errorf("store: scan policy exception: %w", err)
		}
		if e.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
			return nil, fmt.Errorf("store: scan policy exception %d: %w", e.ID, err)
		}
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list policy exceptions: %w", err)
	}
	return out, nil
}

// DeletePolicyException removes one exception.
func (db *DB) DeletePolicyException(ctx context.Context, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM policy_exceptions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete policy exception: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete policy exception: %w", err)
	}
	if n == 0 {
		return ErrPolicyExceptionNotFound
	}
	return nil
}
