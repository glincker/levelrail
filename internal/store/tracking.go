package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Errors returned by the tracking store.
var (
	ErrTrackingConnectionNotFound = errors.New("store: tracking connection not found")
	ErrTrackingConnectionExists   = errors.New("store: tracking connection already exists")
	ErrTrackingConnectionInUse    = errors.New("store: tracking connection is still used by an app")
	ErrTrackingLinkNotFound       = errors.New("store: tracking link not found")
	ErrTrackingLinkExists         = errors.New("store: app is already linked to this tracking connection")
)

// Release mark states.
const (
	TrackingReleaseSent   = "sent"
	TrackingReleaseFailed = "failed"
	// TrackingReleaseClaimed is a mark being sent; its lease ends at claimed_until.
	TrackingReleaseClaimed = "claimed"
)

const trackingSecretsPrefix = "tracking-connection/"

// TrackingConnectionSecretsKey is the secrets namespace holding one connection's API key.
func TrackingConnectionSecretsKey(id string) string { return trackingSecretsPrefix + id }

// TrackingConnection is one error tracking or analytics server. It holds no credential.
type TrackingConnection struct {
	ID       string
	Name     string
	Provider string
	BaseURL  string
	Org      string
	Team     string
	// Shared lets app owners who are not instance admins attach with it.
	Shared        bool
	CreatedBy     string
	CreatedAt     time.Time
	LastCheckedAt time.Time
	LastError     string
	// Outages counts failed passes in a row; the server is left alone until RetryAt.
	Outages int
	RetryAt time.Time
}

// TrackingProject is the project created for one app on one connection.
type TrackingProject struct {
	ID   string
	Slug string
}

// TrackingLink ties one app to one project on a connection.
type TrackingLink struct {
	ID           string
	ServiceName  string
	ConnectionID string
	// AttachmentID is the app integration that carries the variables, empty when the provider sets none.
	AttachmentID   string
	ProjectID      string
	ProjectSlug    string
	ProjectName    string
	ProjectURL     string
	EventCheckedAt time.Time
	EventError     string
	CreatedAt      time.Time
}

// TrackingRelease is one deploy as it was reported to the provider.
type TrackingRelease struct {
	LinkID     string
	DeployID   string
	Version    string
	Status     string
	Error      string
	Attempts   int
	NewErrors  int
	FinishedAt time.Time
	CheckedAt  time.Time
}

// PendingTrackingRelease is a finished deploy its link has not reported yet.
type PendingTrackingRelease struct {
	LinkID      string
	DeployID    string
	CommitSHA   string
	Environment string
	Attempts    int
	FinishedAt  time.Time
}

// TrackingOutcome settles a claimed release. Attempts is the number spent so far and RetryAt the earliest next try.
type TrackingOutcome struct {
	Status   string
	Error    string
	Attempts int
	RetryAt  time.Time
}

const (
	trackingConnectionCols = "id, name, provider, base_url, org, team, shared, created_by, created_at, last_checked_at, last_error, outages, retry_at"
	trackingLinkCols       = "id, service_name, connection_id, COALESCE(attachment_id, ''), project_id, project_slug, project_name, project_url, event_checked_at, event_error, created_at"
	trackingReleaseCols    = "link_id, deploy_id, version, status, error, attempts, new_errors, finished_at, checked_at"
)

func trackingTime(t time.Time) string {
	// ref: 500ae4308e10
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTrackingTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func trackingMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func scanTrackingConnection(sc interface{ Scan(...any) error }) (TrackingConnection, error) {
	var c TrackingConnection
	var created, checked string
	var retry int64
	if err := sc.Scan(&c.ID, &c.Name, &c.Provider, &c.BaseURL, &c.Org, &c.Team, &c.Shared, &c.CreatedBy, &created, &checked, &c.LastError, &c.Outages, &retry); err != nil {
		return TrackingConnection{}, err
	}
	c.CreatedAt, c.LastCheckedAt = parseTrackingTime(created), parseTrackingTime(checked)
	if retry > 0 {
		c.RetryAt = time.UnixMilli(retry).UTC()
	}
	return c, nil
}

func scanTrackingLink(sc interface{ Scan(...any) error }) (TrackingLink, error) {
	var l TrackingLink
	var checked, created string
	if err := sc.Scan(&l.ID, &l.ServiceName, &l.ConnectionID, &l.AttachmentID, &l.ProjectID, &l.ProjectSlug, &l.ProjectName, &l.ProjectURL, &checked, &l.EventError, &created); err != nil {
		return TrackingLink{}, err
	}
	l.EventCheckedAt, l.CreatedAt = parseTrackingTime(checked), parseTrackingTime(created)
	return l, nil
}

func scanTrackingRelease(sc interface{ Scan(...any) error }) (TrackingRelease, error) {
	var r TrackingRelease
	var finished, checked string
	if err := sc.Scan(&r.LinkID, &r.DeployID, &r.Version, &r.Status, &r.Error, &r.Attempts, &r.NewErrors, &finished, &checked); err != nil {
		return TrackingRelease{}, err
	}
	r.FinishedAt, r.CheckedAt = parseTrackingTime(finished), parseTrackingTime(checked)
	return r, nil
}

func queryTracking[T any](ctx context.Context, db *DB, what string, scan func(interface{ Scan(...any) error }) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("store: %s: %w", what, err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %s: %w", what, err)
	}
	return out, nil
}

// ListTrackingConnections returns every connection by name.
func (db *DB) ListTrackingConnections(ctx context.Context) ([]TrackingConnection, error) {
	return queryTracking(ctx, db, "list tracking connections", scanTrackingConnection,
		`SELECT `+trackingConnectionCols+` FROM tracking_connections ORDER BY name`)
}

// GetTrackingConnection returns one connection by id.
func (db *DB) GetTrackingConnection(ctx context.Context, id string) (TrackingConnection, error) {
	c, err := scanTrackingConnection(db.QueryRowContext(ctx, `SELECT `+trackingConnectionCols+` FROM tracking_connections WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return TrackingConnection{}, ErrTrackingConnectionNotFound
	}
	if err != nil {
		return TrackingConnection{}, fmt.Errorf("store: get tracking connection: %w", err)
	}
	return c, nil
}

// CreateTrackingConnection inserts one connection; the name is unique.
func (db *DB) CreateTrackingConnection(ctx context.Context, c TrackingConnection) error {
	_, err := db.ExecContext(ctx, `INSERT INTO tracking_connections (`+trackingConnectionCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.Provider, c.BaseURL, c.Org, c.Team, c.Shared, c.CreatedBy, trackingTime(c.CreatedAt), trackingTime(c.LastCheckedAt), c.LastError, c.Outages, trackingMillis(c.RetryAt))
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint") {
		return ErrTrackingConnectionExists
	}
	if err != nil {
		return fmt.Errorf("store: create tracking connection: %w", err)
	}
	return nil
}

// SetTrackingConnectionCheck records the outcome of the last call; an empty message means it worked.
func (db *DB) SetTrackingConnectionCheck(ctx context.Context, id, message string, at time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE tracking_connections SET last_checked_at = ?, last_error = ? WHERE id = ?`, trackingTime(at), message, id); err != nil {
		return fmt.Errorf("store: set tracking connection check: %w", err)
	}
	return nil
}

// SetTrackingConnectionOutage records how many passes in a row failed and when to try the server again.
func (db *DB) SetTrackingConnectionOutage(ctx context.Context, id string, outages int, retryAt time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE tracking_connections SET outages = ?, retry_at = ? WHERE id = ?`, outages, trackingMillis(retryAt), id); err != nil {
		return fmt.Errorf("store: set tracking connection outage: %w", err)
	}
	return nil
}

// OrphanTrackingKeys names the secrets namespaces whose connection is gone, as after an interrupted disconnect.
// A connection row is written before its key and its id is never used again, so a key without a row is safe to destroy.
func (db *DB) OrphanTrackingKeys(ctx context.Context) ([]string, error) {
	names, err := db.ListSecretServicesWithPrefix(ctx, trackingSecretsPrefix)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	list, err := db.ListTrackingConnections(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(list))
	for _, c := range list {
		known[TrackingConnectionSecretsKey(c.ID)] = true
	}
	return slices.DeleteFunc(names, func(n string) bool { return known[n] }), nil
}

// TrackingWork names what the sync has to do: linked apps, or keys left behind by a deleted connection.
func (db *DB) TrackingWork(ctx context.Context) ([]string, error) {
	links, err := db.ListTrackingLinks(ctx)
	if err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return db.OrphanTrackingKeys(ctx)
	}
	ids := make([]string, len(links))
	for i, l := range links {
		ids[i] = l.ID
	}
	return ids, nil
}

// GetTrackingProject returns the project created earlier for an app, or a zero value when there is none.
func (db *DB) GetTrackingProject(ctx context.Context, app, connectionID string) (TrackingProject, error) {
	var p TrackingProject
	err := db.QueryRowContext(ctx, `SELECT project_id, project_slug FROM tracking_projects WHERE service_name = ? AND connection_id = ?`, app, connectionID).Scan(&p.ID, &p.Slug)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return TrackingProject{}, fmt.Errorf("store: get tracking project: %w", err)
	}
	return p, nil
}

// ClaimTrackingProject records that a project is about to be created for app. It reports false when the app
// started one, on any connection, less than cooldown ago.
func (db *DB) ClaimTrackingProject(ctx context.Context, app, connectionID string, now time.Time, cooldown time.Duration) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO tracking_projects (service_name, connection_id, tried_at)
		SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM tracking_projects WHERE service_name = ? AND tried_at > ?)
		ON CONFLICT (service_name, connection_id) DO UPDATE SET tried_at = excluded.tried_at, project_id = '', project_slug = ''`,
		app, connectionID, trackingMillis(now), app, trackingMillis(now.Add(-cooldown)))
	if err != nil {
		return false, fmt.Errorf("store: claim tracking project: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SaveTrackingProject remembers the project made after ClaimTrackingProject.
func (db *DB) SaveTrackingProject(ctx context.Context, app, connectionID string, p TrackingProject) error {
	if _, err := db.ExecContext(ctx, `UPDATE tracking_projects SET project_id = ?, project_slug = ? WHERE service_name = ? AND connection_id = ?`, p.ID, p.Slug, app, connectionID); err != nil {
		return fmt.Errorf("store: save tracking project: %w", err)
	}
	return nil
}

// DeleteTrackingConnection removes a connection no app uses.
func (db *DB) DeleteTrackingConnection(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM tracking_connections WHERE id = ?`, id)
	if err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint") {
		return ErrTrackingConnectionInUse
	}
	if err != nil {
		return fmt.Errorf("store: delete tracking connection: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTrackingConnectionNotFound
	}
	return nil
}

// CreateTrackingLink links an app to a project.
func (db *DB) CreateTrackingLink(ctx context.Context, l TrackingLink) error {
	attachment := sql.NullString{String: l.AttachmentID, Valid: l.AttachmentID != ""}
	_, err := db.ExecContext(ctx, `INSERT INTO app_tracking_links (id, service_name, connection_id, attachment_id, project_id, project_slug, project_name, project_url, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ServiceName, l.ConnectionID, attachment, l.ProjectID, l.ProjectSlug, l.ProjectName, l.ProjectURL, trackingTime(l.CreatedAt))
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint") {
		return ErrTrackingLinkExists
	}
	if err != nil {
		return fmt.Errorf("store: create tracking link: %w", err)
	}
	return nil
}

// ListTrackingLinks returns every link.
func (db *DB) ListTrackingLinks(ctx context.Context) ([]TrackingLink, error) {
	return queryTracking(ctx, db, "list tracking links", scanTrackingLink,
		`SELECT `+trackingLinkCols+` FROM app_tracking_links ORDER BY service_name, created_at`)
}

// ListTrackingLinksForApp returns one app's links.
func (db *DB) ListTrackingLinksForApp(ctx context.Context, app string) ([]TrackingLink, error) {
	return queryTracking(ctx, db, "list app tracking links", scanTrackingLink,
		`SELECT `+trackingLinkCols+` FROM app_tracking_links WHERE service_name = ? ORDER BY created_at`, app)
}

// DeleteTrackingLink removes a link that carries no app integration, or one whose integration is already gone.
func (db *DB) DeleteTrackingLink(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM app_tracking_links WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete tracking link: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTrackingLinkNotFound
	}
	return nil
}

// SetTrackingLinkEvent records whether a test event reached the project.
func (db *DB) SetTrackingLinkEvent(ctx context.Context, id, message string, at time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE app_tracking_links SET event_checked_at = ?, event_error = ? WHERE id = ?`, trackingTime(at), message, id); err != nil {
		return fmt.Errorf("store: set tracking link event: %w", err)
	}
	return nil
}

// PendingTrackingReleases lists deploys finished after their app was linked and due for a try at now, oldest first
// and at most perConnection for each connection, so one long queue cannot hold back the others.
// Stops, starts and restarts ship nothing new, so they are left out.
func (db *DB) PendingTrackingReleases(ctx context.Context, now time.Time, maxAttempts, perConnection int) ([]PendingTrackingRelease, error) {
	return queryTracking(ctx, db, "pending tracking releases", func(sc interface{ Scan(...any) error }) (PendingTrackingRelease, error) {
		var p PendingTrackingRelease
		var finished string
		err := sc.Scan(&p.LinkID, &p.DeployID, &p.CommitSHA, &p.Environment, &p.Attempts, &finished)
		p.FinishedAt = parseTrackingTime(finished)
		return p, err
	}, `SELECT link_id, deploy_id, commit_sha, environment, attempts, finished_at FROM (
			SELECT l.id AS link_id, d.id AS deploy_id, COALESCE(d.commit_sha, '') AS commit_sha, COALESCE(e.name, '') AS environment,
				COALESCE(r.attempts, 0) AS attempts, d.finished_at AS finished_at,
				ROW_NUMBER() OVER (PARTITION BY l.connection_id ORDER BY d.finished_at, d.id) AS place
			FROM app_tracking_links l
			JOIN deploy_attempts d ON d.service_name = l.service_name
			JOIN desired_services s ON s.name = l.service_name
			LEFT JOIN environments e ON e.id = s.environment_id
			LEFT JOIN tracking_releases r ON r.link_id = l.id AND r.deploy_id = d.id
			WHERE d.status = ? AND d.finished_at >= l.created_at AND d.source NOT IN (?, ?, ?)
				AND (r.deploy_id IS NULL OR (r.status = ? AND r.attempts < ? AND r.next_attempt_at <= ?))
		) WHERE place <= ? ORDER BY finished_at, deploy_id`,
		DeployAttemptStatusSucceeded, DeployAttemptSourceRestart, DeployAttemptSourceStart, DeployAttemptSourceStop,
		TrackingReleaseFailed, maxAttempts, trackingMillis(now), perConnection)
}

// ClaimTrackingRelease takes one try before anything is sent and holds it until the lease ends.
// It reports false when another control plane took it.
func (db *DB) ClaimTrackingRelease(ctx context.Context, p PendingTrackingRelease, version string, until time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO tracking_releases (link_id, deploy_id, version, status, attempts, finished_at, claimed_until)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (link_id, deploy_id) DO UPDATE SET status = excluded.status, error = '', attempts = excluded.attempts,
			version = excluded.version, claimed_until = excluded.claimed_until
			WHERE tracking_releases.attempts = ? AND tracking_releases.status = ?`,
		p.LinkID, p.DeployID, version, TrackingReleaseClaimed, p.Attempts+1, trackingTime(p.FinishedAt), trackingMillis(until), p.Attempts, TrackingReleaseFailed)
	if err != nil {
		return false, fmt.Errorf("store: claim tracking release: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ReleaseTrackingClaims turns claims whose lease ended into failed tries, since their control plane stopped halfway.
func (db *DB) ReleaseTrackingClaims(ctx context.Context, now time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE tracking_releases SET status = ?, error = 'interrupted', claimed_until = 0, next_attempt_at = 0
		WHERE status = ? AND claimed_until <= ?`, TrackingReleaseFailed, TrackingReleaseClaimed, trackingMillis(now)); err != nil {
		return fmt.Errorf("store: release tracking claims: %w", err)
	}
	return nil
}

// FinishTrackingRelease settles the claim made for p. A claim that was lost to its lease changes nothing.
func (db *DB) FinishTrackingRelease(ctx context.Context, p PendingTrackingRelease, o TrackingOutcome) error {
	if _, err := db.ExecContext(ctx, `UPDATE tracking_releases SET status = ?, error = ?, attempts = ?, next_attempt_at = ?, claimed_until = 0
		WHERE link_id = ? AND deploy_id = ? AND status = ? AND attempts = ?`,
		o.Status, o.Error, o.Attempts, trackingMillis(o.RetryAt), p.LinkID, p.DeployID, TrackingReleaseClaimed, p.Attempts+1); err != nil {
		return fmt.Errorf("store: finish tracking release: %w", err)
	}
	return nil
}

// ListTrackingReleases returns a link's newest releases, or only the one for deployID when it is set.
func (db *DB) ListTrackingReleases(ctx context.Context, linkID, deployID string, limit int) ([]TrackingRelease, error) {
	return queryTracking(ctx, db, "list tracking releases", scanTrackingRelease,
		`SELECT `+trackingReleaseCols+` FROM tracking_releases WHERE link_id = ? AND (? = '' OR deploy_id = ?) ORDER BY finished_at DESC LIMIT ?`,
		linkID, deployID, deployID, limit)
}

// SetTrackingReleaseErrors stores how many errors first appeared while a release was live.
func (db *DB) SetTrackingReleaseErrors(ctx context.Context, linkID, deployID string, count int, at time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE tracking_releases SET new_errors = ?, checked_at = ? WHERE link_id = ? AND deploy_id = ?`, count, trackingTime(at), linkID, deployID); err != nil {
		return fmt.Errorf("store: set tracking release errors: %w", err)
	}
	return nil
}

// PruneTrackingReleases drops rows whose deploy is no longer kept.
func (db *DB) PruneTrackingReleases(ctx context.Context) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM tracking_releases WHERE deploy_id NOT IN (SELECT id FROM deploy_attempts)`); err != nil {
		return fmt.Errorf("store: prune tracking releases: %w", err)
	}
	return nil
}
