package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ProxyRepoEngine is the proxy that understands the repository's files.
type ProxyRepoEngine string

// Supported engines.
const (
	ProxyEngineNginx   ProxyRepoEngine = "nginx"
	ProxyEngineHAProxy ProxyRepoEngine = "haproxy"
	ProxyEngineTraefik ProxyRepoEngine = "traefik"
)

// ProxyRepoModeCheck is the only mode: check and report, change nothing.
const ProxyRepoModeCheck = "check"

// ProxyVerdict is the checker's answer. A check that could not run is never a pass.
type ProxyVerdict string

// Checker verdicts.
const (
	ProxyVerdictPassed        ProxyVerdict = "passed"
	ProxyVerdictFailed        ProxyVerdict = "failed"
	ProxyVerdictCouldNotCheck ProxyVerdict = "could_not_check"
)

// ProxyRelease states reached by a check only repository.
const (
	ProxyReleaseFetched  = "fetched"
	ProxyReleaseChecked  = "checked"
	ProxyReleaseRejected = "rejected"
)

// ProxyRepo is one connected configuration repository.
type ProxyRepo struct {
	ID      string
	Name    string
	RepoURL string
	Branch  string
	Path    string
	Engine  ProxyRepoEngine
	// Target names the proxy these files belong to. It is a label only.
	Target        string
	ConnectionID  string
	Mode          string
	Enabled       bool
	CreatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	LastCheckedAt time.Time
	// LastError is a short code for the last failed fetch, empty when it worked.
	LastError  string
	LastCommit string
}

// ProxyFinding points at a file and line. It never carries a secret value.
type ProxyFinding struct {
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	// Snippet is the lines around Line, starting at SnippetStart. It is only
	// filled for files that passed the secret scan.
	Snippet      []string `json:"snippet,omitempty"`
	SnippetStart int      `json:"snippet_start,omitempty"`
}

// ProxyRelease is one commit plus the evidence gathered about it.
type ProxyRelease struct {
	ID        string
	RepoID    string
	Commit    string
	Author    string
	Trigger   string
	State     string
	Verdict   ProxyVerdict
	FileHash  string
	Image     string
	Findings  []ProxyFinding
	Output    string
	CreatedAt time.Time
}

// ErrProxyRepoExists means the name is taken.
var ErrProxyRepoExists = errors.New("store: a proxy repository with this name exists")

const proxyRepoCols = "id, name, repo_url, branch, path, engine, target, connection_id, mode, enabled, created_by, created_at, updated_at, last_checked_at, last_error, last_commit"

const proxyReleaseCols = "id, repo_id, commit_sha, author, triggered, state, verdict, file_hash, image, findings, output, created_at"

// Fixed width so text order is time order.
const proxyTimeLayout = "2006-01-02T15:04:05.000000000Z"

func proxyTime(t time.Time) string {
	// ref: 58fe51ec67cc
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(proxyTimeLayout)
}

func parseProxyRepoTime(s string) time.Time {
	t, _ := time.Parse(proxyTimeLayout, s) // empty or unreadable reads as never
	return t
}

func scanProxyRepo(row rowScanner) (ProxyRepo, error) {
	var r ProxyRepo
	var created, updated, checked string
	err := row.Scan(&r.ID, &r.Name, &r.RepoURL, &r.Branch, &r.Path, &r.Engine, &r.Target, &r.ConnectionID, &r.Mode, &r.Enabled,
		&r.CreatedBy, &created, &updated, &checked, &r.LastError, &r.LastCommit)
	r.CreatedAt, r.UpdatedAt, r.LastCheckedAt = parseProxyRepoTime(created), parseProxyRepoTime(updated), parseProxyRepoTime(checked)
	return r, err
}

// InsertProxyRepo saves a new repository record.
func (db *DB) InsertProxyRepo(ctx context.Context, r ProxyRepo) error {
	_, err := db.ExecContext(ctx, "INSERT INTO proxy_repos ("+proxyRepoCols+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,'','','')",
		r.ID, r.Name, r.RepoURL, r.Branch, r.Path, r.Engine, r.Target, r.ConnectionID, r.Mode, r.Enabled, r.CreatedBy, proxyTime(r.CreatedAt), proxyTime(r.UpdatedAt))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrProxyRepoExists
	}
	if err != nil {
		return fmt.Errorf("store: insert proxy repo: %w", err)
	}
	return nil
}

// GetProxyRepo finds a repository by id or name. An id wins over a name.
func (db *DB) GetProxyRepo(ctx context.Context, idOrName string) (ProxyRepo, bool, error) {
	r, err := scanProxyRepo(db.QueryRowContext(ctx, "SELECT "+proxyRepoCols+" FROM proxy_repos WHERE id = ? OR name = ? ORDER BY id = ? DESC LIMIT 1", idOrName, idOrName, idOrName))
	if errors.Is(err, sql.ErrNoRows) {
		return ProxyRepo{}, false, nil
	}
	if err != nil {
		return ProxyRepo{}, false, fmt.Errorf("store: get proxy repo: %w", err)
	}
	return r, true, nil
}

// ListProxyRepos returns every repository by name.
func (db *DB) ListProxyRepos(ctx context.Context) ([]ProxyRepo, error) {
	rows, err := db.reader().QueryContext(ctx, "SELECT "+proxyRepoCols+" FROM proxy_repos ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("store: list proxy repos: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProxyRepo
	for rows.Next() {
		r, err := scanProxyRepo(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan proxy repo: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteProxyRepo removes a repository with its history.
func (db *DB) DeleteProxyRepo(ctx context.Context, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin delete proxy repo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		"DELETE FROM proxy_releases WHERE repo_id = ?",
		"DELETE FROM proxy_repo_deliveries WHERE repo_id = ?",
		"DELETE FROM proxy_repos WHERE id = ?",
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return fmt.Errorf("store: delete proxy repo: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit delete proxy repo: %w", err)
	}
	return nil
}

// SetProxyRepoChecked records the outcome of the last fetch.
func (db *DB) SetProxyRepoChecked(ctx context.Context, id, commit, errCode string, at time.Time) error {
	if _, err := db.ExecContext(ctx, "UPDATE proxy_repos SET last_commit = ?, last_error = ?, last_checked_at = ? WHERE id = ?", commit, errCode, proxyTime(at), id); err != nil {
		return fmt.Errorf("store: set proxy repo checked: %w", err)
	}
	return nil
}

// InsertProxyRelease adds one evidence row.
func (db *DB) InsertProxyRelease(ctx context.Context, r ProxyRelease) error {
	findings, err := json.Marshal(r.Findings)
	if err != nil {
		return fmt.Errorf("store: encode findings: %w", err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO proxy_releases ("+proxyReleaseCols+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?)",
		r.ID, r.RepoID, r.Commit, r.Author, r.Trigger, r.State, r.Verdict, r.FileHash, r.Image, string(findings), r.Output, proxyTime(r.CreatedAt)); err != nil {
		return fmt.Errorf("store: insert proxy release: %w", err)
	}
	return nil
}

// ListProxyReleases returns the newest releases first.
func (db *DB) ListProxyReleases(ctx context.Context, repoID string, limit int) ([]ProxyRelease, error) {
	rows, err := db.reader().QueryContext(ctx, "SELECT "+proxyReleaseCols+" FROM proxy_releases WHERE repo_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?", repoID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list proxy releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProxyRelease
	for rows.Next() {
		var r ProxyRelease
		var findings, created string
		if err := rows.Scan(&r.ID, &r.RepoID, &r.Commit, &r.Author, &r.Trigger, &r.State, &r.Verdict, &r.FileHash, &r.Image, &findings, &r.Output, &created); err != nil {
			return nil, fmt.Errorf("store: scan proxy release: %w", err)
		}
		if err := json.Unmarshal([]byte(findings), &r.Findings); err != nil {
			return nil, fmt.Errorf("store: decode findings: %w", err)
		}
		r.CreatedAt = parseProxyRepoTime(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// LatestProxyRelease returns the newest release of a repository.
func (db *DB) LatestProxyRelease(ctx context.Context, repoID string) (ProxyRelease, bool, error) {
	list, err := db.ListProxyReleases(ctx, repoID, 1)
	if err != nil || len(list) == 0 {
		return ProxyRelease{}, false, err
	}
	return list[0], true, nil
}

// PruneProxyReleases keeps the newest keep rows of one repository.
func (db *DB) PruneProxyReleases(ctx context.Context, repoID string, keep int) error {
	if keep <= 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM proxy_releases WHERE repo_id = ? AND id NOT IN (
		SELECT id FROM proxy_releases WHERE repo_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?)`, repoID, repoID, keep); err != nil {
		return fmt.Errorf("store: prune proxy releases: %w", err)
	}
	return nil
}

// ClaimProxyDelivery records a webhook delivery id. False means it was seen
// before. Old ids are dropped once they are older than forgetBefore.
func (db *DB) ClaimProxyDelivery(ctx context.Context, repoID, deliveryID string, now, forgetBefore time.Time) (bool, error) {
	if _, err := db.ExecContext(ctx, "DELETE FROM proxy_repo_deliveries WHERE received_at < ?", proxyTime(forgetBefore)); err != nil {
		return false, fmt.Errorf("store: prune proxy deliveries: %w", err)
	}
	res, err := db.ExecContext(ctx, "INSERT OR IGNORE INTO proxy_repo_deliveries (repo_id, delivery_id, received_at) VALUES (?,?,?)", repoID, deliveryID, proxyTime(now))
	if err != nil {
		return false, fmt.Errorf("store: claim proxy delivery: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
