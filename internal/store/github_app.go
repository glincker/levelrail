package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrGitHubAppConnectionNotFound is returned by GetGitHubAppConnection
// and UpdateGitHubAppInstallation/DeleteGitHubAppConnection when no
// github_app_connections row exists, i.e. the App has never been
// registered through the manifest flow.
var ErrGitHubAppConnectionNotFound = errors.New("store: github app connection not found")

// GitHubAppConnection is the single-row github_app_connections table
// (migrations/0034_github_app_connection.sql). No secret fields: see
// that migration's own comment for why client_secret/webhook_secret/the
// PEM private key live in internal/secrets instead, under
// GitHubAppSecretsKey().
type GitHubAppConnection struct {
	AppID    int64
	ClientID string
	// Slug is the App's github.com/apps/<slug> URL segment (migrations/0282).
	// Nil for a connection created before that migration, until the next
	// successful installation check backfills it (GitHub's installation
	// API response doesn't carry it, so a plain nil stays nil until the
	// operator re-registers or an "add org" attempt has somewhere to
	// resolve it from; see handleListGitHubAppInstallations's own doc
	// comment for the current gap).
	Slug *string
	// InstanceURL is the GitHub instance this App is registered
	// against: "https://github.com" for every connection until GitHub
	// Enterprise Server support (migrations/0061), a real GHES base URL
	// after. Never empty: the migration backfills the column, and
	// SaveGitHubAppConnection requires a caller to pass one.
	InstanceURL string
	CreatedAt   string
	// InstallationID and AccountLogin are nil until the App has been
	// installed on a GitHub account/org (the redirect
	// GET /api/v1/github-app/installed records). Pointers, not a
	// zero-value sentinel, since 0 is not a distinguishable "unset" value
	// for an installation ID.
	InstallationID *int64
	AccountLogin   *string
}

// GitHubAppSecretsKey is the internal/secrets serviceName the GitHub
// App's client_secret, webhook_secret, and PEM private key are stored
// under (envKeys "client_secret", "webhook_secret", "private_key").
func GitHubAppSecretsKey() string {
	return "github-app/connection"
}

// SaveGitHubAppConnection inserts or replaces the single
// github_app_connections row (id=1). Called once, right after a
// successful manifest code exchange
// (internal/api's handleGitHubAppCallback): InstallationID and
// AccountLogin are always nil at this point, since installation happens
// in a separate, later redirect. INSERT OR REPLACE rather than a plain
// INSERT: a second registration (after a prior connection was removed
// via DeleteGitHubAppConnection) must succeed without a caller having to
// know whether a row already exists.
func (db *DB) SaveGitHubAppConnection(ctx context.Context, c GitHubAppConnection) error {
	return saveGitHubAppConnection(ctx, db, c)
}

func saveGitHubAppConnection(ctx context.Context, q execer, c GitHubAppConnection) error {
	_, err := q.ExecContext(ctx, `
		INSERT OR REPLACE INTO github_app_connections
			(id, app_id, client_id, slug, instance_url, installation_id, account_login, created_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
	`, c.AppID, c.ClientID, nullableString(c.Slug), c.InstanceURL, nullableInt64(c.InstallationID), nullableString(c.AccountLogin), c.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: save github app connection: %w", err)
	}
	return nil
}

// GetGitHubAppConnection returns the single github_app_connections row,
// or ErrGitHubAppConnectionNotFound if the App has never been
// registered.
func (db *DB) GetGitHubAppConnection(ctx context.Context) (GitHubAppConnection, error) {
	var (
		c              GitHubAppConnection
		slug           sql.NullString
		installationID sql.NullInt64
		accountLogin   sql.NullString
	)
	err := db.reader().QueryRowContext(ctx, `
		SELECT app_id, client_id, slug, instance_url, installation_id, account_login, created_at
		FROM github_app_connections
		WHERE id = 1
	`).Scan(&c.AppID, &c.ClientID, &slug, &c.InstanceURL, &installationID, &accountLogin, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return GitHubAppConnection{}, ErrGitHubAppConnectionNotFound
	}
	if err != nil {
		return GitHubAppConnection{}, fmt.Errorf("store: get github app connection: %w", err)
	}
	if slug.Valid {
		v := slug.String
		c.Slug = &v
	}
	if installationID.Valid {
		v := installationID.Int64
		c.InstallationID = &v
	}
	if accountLogin.Valid {
		v := accountLogin.String
		c.AccountLogin = &v
	}
	return c, nil
}

// UpdateGitHubAppInstallation records the installation_id and account
// login GitHub's post-install redirect
// (GET /api/v1/github-app/installed) reports. Returns
// ErrGitHubAppConnectionNotFound if the App itself was never
// registered: an installation can't exist without an App to install.
func (db *DB) UpdateGitHubAppInstallation(ctx context.Context, installationID int64, accountLogin string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE github_app_connections
		SET installation_id = ?, account_login = ?
		WHERE id = 1
	`, installationID, accountLogin)
	if err != nil {
		return fmt.Errorf("store: update github app installation: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update github app installation: %w", err)
	}
	if n == 0 {
		return ErrGitHubAppConnectionNotFound
	}
	return nil
}

// DeleteGitHubAppConnection removes the single github_app_connections
// row, the "disconnect" action. Returns ErrGitHubAppConnectionNotFound
// if nothing was connected. Its installations go in the same transaction,
// since they are only meaningful for that App.
//
// This does not reach out to GitHub to delete or uninstall the App
// there, and it does not delete the client_secret/webhook_secret/
// private_key values internal/secrets still holds under
// GitHubAppSecretsKey(): the same known, documented gap
// DeleteBackupTarget's own doc comment already accepts for backup
// target credentials, since internal/secrets.Manager has no delete
// operation today. A re-registration (SaveGitHubAppConnection) simply
// overwrites those secret values with the new App's own.
func (db *DB) DeleteGitHubAppConnection(ctx context.Context) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete github app connection: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `DELETE FROM github_app_connections WHERE id = 1`)
	if err != nil {
		return fmt.Errorf("store: delete github app connection: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete github app connection: %w", err)
	}
	if n == 0 {
		return ErrGitHubAppConnectionNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM github_app_installations`); err != nil {
		return fmt.Errorf("store: delete github app installations: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete github app connection: %w", err)
	}
	return nil
}

// ErrGitHubAppInstallationNotFound is returned by
// UpdateGitHubAppInstallationAccountType and DeleteGitHubAppInstallation
// when no github_app_installations row matches the given id.
var ErrGitHubAppInstallationNotFound = errors.New("store: github app installation not found")

// GitHubAppInstallation is one row of github_app_installations
// (migrations/0282), one GitHub account or org the platform's single
// GitHub App has been installed into. Unlike GitHubAppConnection (the
// App's own one-time registration), this table is one-to-many: an admin
// can connect any number of accounts/orgs.
type GitHubAppInstallation struct {
	ID             int64
	InstallationID int64
	AccountLogin   string
	// AccountType is "user" or "organization" (migrations/0282's CHECK
	// constraint), lowercased to match githubapp.InstallationInfo.
	AccountType string
	ConnectedAt string
}

// UpsertGitHubAppInstallation records an installation by installation_id:
// a first-time id inserts a new row, a repeat id (re-authorizing, or
// GitHub's installation_repositories webhook firing again) updates
// account_login/account_type in place rather than creating a duplicate.
// This single upsert is what makes "connect the first org" and "add
// another org" the same code path in handleGitHubAppInstalled.
func (db *DB) UpsertGitHubAppInstallation(ctx context.Context, installationID int64, accountLogin, accountType string) error {
	return upsertGitHubAppInstallation(ctx, db, installationID, accountLogin, accountType)
}

func upsertGitHubAppInstallation(ctx context.Context, q execer, installationID int64, accountLogin, accountType string) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO github_app_installations (installation_id, account_login, account_type, connected_at)
		VALUES (?, ?, ?, datetime('now'))
		ON CONFLICT(installation_id) DO UPDATE SET
			account_login = excluded.account_login,
			account_type = excluded.account_type
	`, installationID, accountLogin, accountType)
	if err != nil {
		return fmt.Errorf("store: upsert github app installation: %w", err)
	}
	return nil
}

// ListGitHubAppInstallations returns every connected account/org, oldest
// first (the order accounts were connected in, so "Personal" or the
// first org an admin ever connected stays first in the picker).
func (db *DB) ListGitHubAppInstallations(ctx context.Context) ([]GitHubAppInstallation, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, installation_id, account_login, account_type, connected_at
		FROM github_app_installations
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list github app installations: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []GitHubAppInstallation
	for rows.Next() {
		var inst GitHubAppInstallation
		if err := rows.Scan(&inst.ID, &inst.InstallationID, &inst.AccountLogin, &inst.AccountType, &inst.ConnectedAt); err != nil {
			return nil, fmt.Errorf("store: scan github app installation: %w", err)
		}
		out = append(out, inst)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list github app installations: %w", err)
	}
	return out, nil
}

// DeleteGitHubAppInstallation removes one connected account/org by its
// github_app_installations id (not GitHub's installation_id). Callers
// must check for in-use git sources first: this does no such check
// itself, matching DeleteGitHubAppConnection's own division of
// responsibility (the store layer does the write, internal/api owns the
// business rule).
func (db *DB) DeleteGitHubAppInstallation(ctx context.Context, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM github_app_installations WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete github app installation: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete github app installation: %w", err)
	}
	if n == 0 {
		return ErrGitHubAppInstallationNotFound
	}
	return nil
}

// GitHubAppReplacement is everything ReplaceGitHubApp writes at once.
type GitHubAppReplacement struct {
	Connection       GitHubAppConnection
	SealedPrivateKey []byte
	// KeepOtherSecrets keeps client_secret and webhook_secret, for a key rotation of the same App.
	KeepOtherSecrets bool
	Installations    []GitHubAppInstallation
	// RemoveInstallationIDs are row ids, not GitHub's installation ids.
	RemoveInstallationIDs []int64
}

// ReplaceGitHubApp swaps the connection, its private key and its installations
// in one transaction, so a failure leaves the previous App working.
func (db *DB) ReplaceGitHubApp(ctx context.Context, r GitHubAppReplacement) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: replace github app: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	key := GitHubAppSecretsKey()
	if err := saveSecretValue(ctx, tx, key, "private_key", r.SealedPrivateKey); err != nil {
		return err
	}
	if !r.KeepOtherSecrets {
		if _, err := tx.ExecContext(ctx, `DELETE FROM service_secret_values WHERE service_name = ? AND env_key <> 'private_key'`, key); err != nil {
			return fmt.Errorf("store: drop previous github app secrets: %w", err)
		}
	}
	if err := saveGitHubAppConnection(ctx, tx, r.Connection); err != nil {
		return err
	}
	for _, id := range r.RemoveInstallationIDs {
		if _, err := tx.ExecContext(ctx, `DELETE FROM github_app_installations WHERE id = ?`, id); err != nil {
			return fmt.Errorf("store: drop stale github app installation: %w", err)
		}
	}
	for _, in := range r.Installations {
		if err := upsertGitHubAppInstallation(ctx, tx, in.InstallationID, in.AccountLogin, in.AccountType); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: replace github app: %w", err)
	}
	return nil
}

// nullableInt64 converts a possibly-nil *int64 field to the
// database/sql type ExecContext needs to write either a real value or a
// genuine SQL NULL, mirroring nullableString below for the same reason.
func nullableInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

// nullableString converts a possibly-nil *string field the same way
// nullableInt64 does.
func nullableString(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}
