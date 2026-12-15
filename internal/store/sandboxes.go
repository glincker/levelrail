package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// SandboxKind labels every sandbox row and the resources it owns.
const SandboxKind = "sandbox"

// ErrSandboxNotFound is returned when no sandbox row matches.
var ErrSandboxNotFound = errors.New("store: sandbox not found")

// ErrSandboxNameTaken is returned when a sandbox name is already in use.
var ErrSandboxNameTaken = errors.New("store: sandbox name taken")

// Sandbox is one short-lived cloned environment. Apps lists every app it created,
// so teardown removes exactly those.
type Sandbox struct {
	ID                  string
	Name                string
	Kind                string
	OwnerType           string
	OwnerID             string
	OwnerName           string
	ProjectID           string
	EnvironmentID       string
	SourceEnvironmentID string
	SourceApp           string
	Ref                 string
	Apps                []string
	URLs                []string
	Status              string
	CreatedAt           int64
	ExpiresAt           int64
}

// NewSandboxID mints a random sandbox id.
func NewSandboxID() (string, error) {
	// ref: 844f7c4230d8
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate sandbox id: %w", err)
	}
	return "sbx_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

const sandboxColumns = `id, name, kind, owner_type, owner_id, owner_name, project_id, environment_id,
	source_environment_id, source_app, ref, apps, urls, status, created_at, expires_at`

// SaveSandbox inserts a sandbox row.
func (db *DB) SaveSandbox(ctx context.Context, s Sandbox) error {
	apps, err := json.Marshal(nonNilStrings(s.Apps))
	if err != nil {
		return fmt.Errorf("store: encode sandbox apps: %w", err)
	}
	urls, err := json.Marshal(nonNilStrings(s.URLs))
	if err != nil {
		return fmt.Errorf("store: encode sandbox urls: %w", err)
	}
	kind := s.Kind
	if kind == "" {
		kind = SandboxKind
	}
	_, err = db.ExecContext(ctx, `INSERT INTO sandboxes (`+sandboxColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, s.Name, kind, s.OwnerType, s.OwnerID, s.OwnerName, s.ProjectID, s.EnvironmentID,
		s.SourceEnvironmentID, s.SourceApp, s.Ref, string(apps), string(urls), s.Status, s.CreatedAt, s.ExpiresAt)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrSandboxNameTaken
		}
		return fmt.Errorf("store: save sandbox: %w", err)
	}
	return nil
}

// GetSandbox returns one sandbox by id.
func (db *DB) GetSandbox(ctx context.Context, id string) (Sandbox, error) {
	row := db.QueryRowContext(ctx, `SELECT `+sandboxColumns+` FROM sandboxes WHERE id = ?`, id)
	s, err := scanSandbox(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Sandbox{}, ErrSandboxNotFound
	}
	return s, err
}

// ListSandboxes returns every sandbox, newest first.
func (db *DB) ListSandboxes(ctx context.Context) ([]Sandbox, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+sandboxColumns+` FROM sandboxes ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list sandboxes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Sandbox
	for rows.Next() {
		s, err := scanSandbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SetSandboxExpiry moves a sandbox's expiry.
func (db *DB) SetSandboxExpiry(ctx context.Context, id string, expiresAt int64) error {
	res, err := db.ExecContext(ctx, `UPDATE sandboxes SET expires_at = ? WHERE id = ?`, expiresAt, id)
	if err != nil {
		return fmt.Errorf("store: set sandbox expiry: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSandboxNotFound
	}
	return nil
}

// SetSandboxStatus records the build state of a sandbox.
func (db *DB) SetSandboxStatus(ctx context.Context, id, status string) error {
	res, err := db.ExecContext(ctx, `UPDATE sandboxes SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return fmt.Errorf("store: set sandbox status: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSandboxNotFound
	}
	return nil
}

// SetSandboxContents records the apps and URLs the sandbox ended up with.
func (db *DB) SetSandboxContents(ctx context.Context, id string, apps, urls []string) error {
	a, err := json.Marshal(nonNilStrings(apps))
	if err != nil {
		return fmt.Errorf("store: encode sandbox apps: %w", err)
	}
	u, err := json.Marshal(nonNilStrings(urls))
	if err != nil {
		return fmt.Errorf("store: encode sandbox urls: %w", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE sandboxes SET apps = ?, urls = ? WHERE id = ?`, string(a), string(u), id); err != nil {
		return fmt.Errorf("store: set sandbox contents: %w", err)
	}
	return nil
}

// DeleteSandbox removes the row. A missing row is not an error, so teardown is idempotent.
func (db *DB) DeleteSandbox(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM sandboxes WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete sandbox: %w", err)
	}
	return nil
}

type sandboxScanner interface{ Scan(dest ...any) error }

func scanSandbox(sc sandboxScanner) (Sandbox, error) {
	var s Sandbox
	var apps, urls string
	if err := sc.Scan(&s.ID, &s.Name, &s.Kind, &s.OwnerType, &s.OwnerID, &s.OwnerName, &s.ProjectID, &s.EnvironmentID,
		&s.SourceEnvironmentID, &s.SourceApp, &s.Ref, &apps, &urls, &s.Status, &s.CreatedAt, &s.ExpiresAt); err != nil {
		return Sandbox{}, err
	}
	if err := json.Unmarshal([]byte(apps), &s.Apps); err != nil {
		return Sandbox{}, fmt.Errorf("store: decode sandbox apps: %w", err)
	}
	if err := json.Unmarshal([]byte(urls), &s.URLs); err != nil {
		return Sandbox{}, fmt.Errorf("store: decode sandbox urls: %w", err)
	}
	return s, nil
}
