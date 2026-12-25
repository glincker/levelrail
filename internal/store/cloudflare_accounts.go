package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// CloudflarePrimaryAccountID is the first account, the one every single account caller uses.
const CloudflarePrimaryAccountID = "primary"

const cloudflareAccountDefaultName = "Cloudflare"

var (
	// ErrCloudflareAccountNotFound means no account has that id.
	ErrCloudflareAccountNotFound = errors.New("store: cloudflare account not found")
	// ErrCloudflareAccountExists means another account already has that name.
	ErrCloudflareAccountExists = errors.New("store: a cloudflare account with this name already exists")
)

// CloudflareAccount is one named connection and the zones its token sees, never the token.
type CloudflareAccount struct {
	ID   string
	Name string
	CloudflareHub
	Zones []string
	// ZonesAt is zero until the zones were listed with the current token.
	ZonesAt time.Time
}

const cloudflareAccountCols = `id, name, secret_ref, token_type, account_id, last_check, checked_at, expires_at, not_before, zones_at, created_at`

func scanCloudflareAccount(scan func(...any) error) (CloudflareAccount, error) {
	// ref: 05ee1311d63b
	var a CloudflareAccount
	var checked, expires, before, zones, created string
	if err := scan(&a.ID, &a.Name, &a.SecretRef, &a.TokenType, &a.AccountID, &a.LastCheck, &checked, &expires, &before, &zones, &created); err != nil {
		return CloudflareAccount{}, err
	}
	a.CheckedAt, a.ExpiresAt, a.NotBefore = parseHubTime(checked), parseHubTime(expires), parseHubTime(before)
	a.ZonesAt, a.CreatedAt = parseHubTime(zones), parseHubTime(created)
	return a, nil
}

// GetCloudflareAccount returns one account without its zones, or ErrCloudflareAccountNotFound.
func (db *DB) GetCloudflareAccount(ctx context.Context, id string) (*CloudflareAccount, error) {
	a, err := scanCloudflareAccount(db.QueryRowContext(ctx, `SELECT `+cloudflareAccountCols+` FROM cloudflare_accounts WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCloudflareAccountNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get cloudflare account: %w", err)
	}
	return &a, nil
}

// ListCloudflareAccounts returns every account with its zones, the primary first, then oldest first.
func (db *DB) ListCloudflareAccounts(ctx context.Context) ([]CloudflareAccount, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+cloudflareAccountCols+` FROM cloudflare_accounts ORDER BY id = ? DESC, created_at, id`, CloudflarePrimaryAccountID)
	if err != nil {
		return nil, fmt.Errorf("store: list cloudflare accounts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []CloudflareAccount{}
	index := map[string]int{}
	for rows.Next() {
		a, err := scanCloudflareAccount(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan cloudflare account: %w", err)
		}
		index[a.ID] = len(out)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list cloudflare accounts: %w", err)
	}
	zones, err := db.QueryContext(ctx, `SELECT account, zone FROM cloudflare_account_zones ORDER BY zone`)
	if err != nil {
		return nil, fmt.Errorf("store: list cloudflare account zones: %w", err)
	}
	defer func() { _ = zones.Close() }()
	for zones.Next() {
		var id, zone string
		if err := zones.Scan(&id, &zone); err != nil {
			return nil, fmt.Errorf("store: scan cloudflare account zone: %w", err)
		}
		if i, ok := index[id]; ok {
			out[i].Zones = append(out[i].Zones, zone)
		}
	}
	if err := zones.Err(); err != nil {
		return nil, fmt.Errorf("store: list cloudflare account zones: %w", err)
	}
	return out, nil
}

// SaveCloudflareAccount inserts or updates an account, keeping its created_at. An empty name keeps
// the stored one, or picks a free one. It drops the cached zones, the token may have changed.
func (db *DB) SaveCloudflareAccount(ctx context.Context, a CloudflareAccount) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save cloudflare account: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if a.Name == "" {
		if a.Name, err = cloudflareAccountName(ctx, tx, a.ID); err != nil {
			return err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = tx.ExecContext(ctx, `INSERT INTO cloudflare_accounts (id, name, secret_ref, token_type, account_id, last_check, checked_at, expires_at, not_before, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, secret_ref = excluded.secret_ref, token_type = excluded.token_type,
			account_id = excluded.account_id, last_check = excluded.last_check, checked_at = excluded.checked_at,
			expires_at = excluded.expires_at, not_before = excluded.not_before, zones_at = '', updated_at = excluded.updated_at`,
		a.ID, a.Name, a.SecretRef, a.TokenType, a.AccountID, a.LastCheck, hubTime(a.CheckedAt), hubTime(a.ExpiresAt), hubTime(a.NotBefore), now, now)
	if isUniqueViolation(err) {
		return ErrCloudflareAccountExists
	}
	if err != nil {
		return fmt.Errorf("store: save cloudflare account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM cloudflare_account_zones WHERE account = ?`, a.ID); err != nil {
		return fmt.Errorf("store: clear cloudflare account zones: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save cloudflare account: %w", err)
	}
	return nil
}

// cloudflareAccountName returns the stored name of id, or the first free default name.
func cloudflareAccountName(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT name FROM cloudflare_accounts WHERE id = ?`, id).Scan(&name)
	if err == nil {
		return name, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("store: read cloudflare account name: %w", err)
	}
	name = cloudflareAccountDefaultName
	for n := 2; ; n++ {
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cloudflare_accounts WHERE name = ?)`, name).Scan(&taken); err != nil {
			return "", fmt.Errorf("store: pick cloudflare account name: %w", err)
		}
		if !taken {
			return name, nil
		}
		name = fmt.Sprintf("%s %d", cloudflareAccountDefaultName, n)
	}
}

// RenameCloudflareAccount changes only the name.
func (db *DB) RenameCloudflareAccount(ctx context.Context, id, name string) error {
	res, err := db.ExecContext(ctx, `UPDATE cloudflare_accounts SET name = ?, updated_at = ? WHERE id = ?`, name, time.Now().UTC().Format(time.RFC3339), id)
	if isUniqueViolation(err) {
		return ErrCloudflareAccountExists
	}
	if err != nil {
		return fmt.Errorf("store: rename cloudflare account: %w", err)
	}
	return cloudflareAccountTouched(res)
}

func cloudflareAccountTouched(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update cloudflare account: %w", err)
	}
	if n == 0 {
		return ErrCloudflareAccountNotFound
	}
	return nil
}

// SetCloudflareAccountZones replaces the zones an account sees and marks them as listed.
func (db *DB) SetCloudflareAccountZones(ctx context.Context, id string, zones []string, at time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set cloudflare account zones: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE cloudflare_accounts SET zones_at = ? WHERE id = ?`, hubTime(at), id)
	if err != nil {
		return fmt.Errorf("store: set cloudflare account zones: %w", err)
	}
	if err := cloudflareAccountTouched(res); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM cloudflare_account_zones WHERE account = ?`, id); err != nil {
		return fmt.Errorf("store: clear cloudflare account zones: %w", err)
	}
	for _, z := range zones {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO cloudflare_account_zones (account, zone) VALUES (?, ?)`, id, z); err != nil {
			return fmt.Errorf("store: save cloudflare account zone: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set cloudflare account zones: %w", err)
	}
	return nil
}

// DeleteCloudflareAccount removes an account and its zones; it is a no-op when none exists.
func (db *DB) DeleteCloudflareAccount(ctx context.Context, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete cloudflare account: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM cloudflare_accounts WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete cloudflare account: %w", err)
	}
	// Only the primary has a connection ref, so removing another account keeps its bindings.
	if id == CloudflarePrimaryAccountID {
		if err := forgetConnectionRef(ctx, tx, ConnectionRefCloudflareHub); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete cloudflare account: %w", err)
	}
	return nil
}
