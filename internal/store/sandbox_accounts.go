package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrSandboxAccountNotFound means no sandbox provider account has that id.
	ErrSandboxAccountNotFound = errors.New("store: sandbox account not found")
	// ErrSandboxAccountExists means another account already has that name.
	ErrSandboxAccountExists = errors.New("store: a sandbox account with this name already exists")
)

// SandboxAccount is one connected sandbox provider account. Its key lives in the secrets manager.
type SandboxAccount struct {
	ID        string
	Provider  string
	Name      string
	Login     string
	CreatedAt time.Time
}

// CreateSandboxAccount inserts an account.
func (db *DB) CreateSandboxAccount(ctx context.Context, a SandboxAccount) error {
	// ref: 434f15fca133
	_, err := db.ExecContext(ctx, `INSERT INTO sandbox_accounts (id, provider, name, login, created_at) VALUES (?, ?, ?, ?, ?)`,
		a.ID, a.Provider, a.Name, a.Login, hubTime(a.CreatedAt))
	if isUniqueViolation(err) {
		return ErrSandboxAccountExists
	}
	if err != nil {
		return fmt.Errorf("store: create sandbox account: %w", err)
	}
	return nil
}

// ListSandboxAccounts returns every account, oldest first.
func (db *DB) ListSandboxAccounts(ctx context.Context) ([]SandboxAccount, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, provider, name, login, created_at FROM sandbox_accounts ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list sandbox accounts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []SandboxAccount{}
	for rows.Next() {
		var a SandboxAccount
		var created string
		if err := rows.Scan(&a.ID, &a.Provider, &a.Name, &a.Login, &created); err != nil {
			return nil, fmt.Errorf("store: scan sandbox account: %w", err)
		}
		a.CreatedAt = parseHubTime(created)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list sandbox accounts: %w", err)
	}
	return out, nil
}

// GetSandboxAccount returns one account or ErrSandboxAccountNotFound.
func (db *DB) GetSandboxAccount(ctx context.Context, id string) (*SandboxAccount, error) {
	var a SandboxAccount
	var created string
	err := db.QueryRowContext(ctx, `SELECT id, provider, name, login, created_at FROM sandbox_accounts WHERE id = ?`, id).
		Scan(&a.ID, &a.Provider, &a.Name, &a.Login, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSandboxAccountNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get sandbox account: %w", err)
	}
	a.CreatedAt = parseHubTime(created)
	return &a, nil
}

// DeleteSandboxAccount removes an account row.
func (db *DB) DeleteSandboxAccount(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM sandbox_accounts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete sandbox account: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: delete sandbox account: %w", err)
	} else if n == 0 {
		return ErrSandboxAccountNotFound
	}
	return nil
}
