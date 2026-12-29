package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// StaticSite is what internal/reconcile/ingress's controller reads to
// point Caddy's file_server handler directly at a directory on disk, no
// container involved. See migrations/0015_static_sites.sql for why this
// is a separate table from DesiredService rather than a variant of it:
// build.type: static (served directly by the embedded Caddy) has no
// image, no port, and no running container to converge to, so it
// never belongs in desired_services at all.
type StaticSite struct {
	Name    string
	Domains []string
	// RootDir is the local filesystem directory internal/deploy copied
	// this site's built static files into (under the control plane's
	// data directory, never the ephemeral git checkout dir itself, which
	// a caller like internal/webhook removes as soon as the deploy call
	// returns). The ingress controller passes this straight to Caddy's
	// file_server handler as its root.
	RootDir string
	// UpdatedAt is when the row was last written; zero if unparseable.
	UpdatedAt time.Time
	// KeepAppDomains unions the app's stored domains into Domains inside the
	// save transaction, so a redeploy keeps domains added through the API.
	KeepAppDomains bool
	// Owner is the app group that deployed the site, "" when unknown. Saving "" keeps the stored owner.
	Owner string
}

var (
	previewSiteName  = regexp.MustCompile(`^.+-pr-[0-9]+(-.+)?$`)
	previewGroupName = regexp.MustCompile(`^.+-pr-[0-9]+$`)
)

// StaticSiteGroupNames lists every app group name that can produce a site called name: "a", "a-b" and
// "a-b-c" for "a-b-c", and for a preview only the preview's own group.
func StaticSiteGroupNames(name string) []string {
	preview := previewSiteName.MatchString(name)
	var out []string
	for i := 1; i <= len(name); i++ {
		if i < len(name) && name[i] != '-' {
			continue
		}
		if !preview || previewGroupName.MatchString(name[:i]) {
			out = append(out, name[:i])
		}
	}
	return out
}

// groupHoldsStaticSite reports whether app group id owns a site, or may own one with no recorded owner.
// A site named like a service belongs to that service.
func groupHoldsStaticSite(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name, owner FROM static_sites
		WHERE owner = ? OR (owner = '' AND name NOT IN (SELECT name FROM desired_services))`, id)
	if err != nil {
		return false, fmt.Errorf("static sites of app %q: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name, owner string
		if err := rows.Scan(&name, &owner); err != nil {
			return false, fmt.Errorf("static sites of app %q: %w", id, err)
		}
		if owner == id || slices.Contains(StaticSiteGroupNames(name), id) {
			return true, nil
		}
	}
	return false, rows.Err()
}

// SaveStaticSite creates or fully replaces a static site's desired
// state, the same "whole record, one write" shape SaveDesiredService
// uses for container services: internal/deploy.Pipeline always produces
// a complete StaticSite from one app.yaml service block, never a partial
// update.
//
// The whole write, including reconciling site.Domains against
// static_site_domains, happens in one transaction: either the site's
// state and its domain claims both land, or neither does. Returns
// *ErrDomainTaken (via errors.As) if any domain in site.Domains is
// already claimed by a different static site or by a container service
// (domainOwner checks both service_domains and static_site_domains);
// the caller's entire write is rejected in that case, matching
// SaveDesiredService's own domain-conflict behavior.
func (db *DB) SaveStaticSite(ctx context.Context, site StaticSite) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save static site %q: begin transaction: %w", site.Name, err)
	}
	defer func() {
		_ = tx.Rollback() // no-op if Commit already succeeded
	}()

	if site.KeepAppDomains {
		// Read in this tx so a domain removed meanwhile is not re-claimed.
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT domains FROM desired_services WHERE name = ?`, site.Name).Scan(&raw)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return fmt.Errorf("store: save static site %q: read app domains: %w", site.Name, err)
		default:
			stored, derr := decodeDomainList(raw)
			if derr != nil {
				return fmt.Errorf("store: save static site %q: decode app domains: %w", site.Name, derr)
			}
			site.Domains = unionDomains(site.Domains, stored)
		}
	}
	domainsJSON, err := json.Marshal(nonNilSlice(site.Domains))
	if err != nil {
		return fmt.Errorf("store: marshal domains for static site %q: %w", site.Name, err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO static_sites (name, domains, root_dir, updated_at, owner)
		VALUES (?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), ?)
		ON CONFLICT (name) DO UPDATE SET
			domains    = excluded.domains,
			root_dir   = excluded.root_dir,
			updated_at = excluded.updated_at,
			owner      = CASE WHEN excluded.owner = '' THEN static_sites.owner ELSE excluded.owner END
	`, site.Name, string(domainsJSON), site.RootDir, site.Owner)
	if err != nil {
		return fmt.Errorf("store: save static site %q: %w", site.Name, err)
	}

	if err := claimStaticSiteDomains(ctx, tx, site.Name, site.Domains); err != nil {
		return fmt.Errorf("store: save static site %q: %w", site.Name, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save static site %q: commit: %w", site.Name, err)
	}
	return nil
}

// unionDomains appends extra's names missing from base, lowercased and in stable order.
func unionDomains(base, extra []string) []string {
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, d := range append(append([]string{}, base...), extra...) {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// lastStaticDomain picks the given domain only when no app or standalone domain
// also holds it, so releasing the site's claim drops its settings.
const lastStaticDomain = `SELECT domain FROM static_site_domains WHERE domain = ?
	AND domain NOT IN (SELECT domain FROM service_domains)
	AND domain NOT IN (SELECT domain FROM standalone_domains)`

// releaseStaticSiteDomains drops the site's claims missing from keep, settling
// their maintenance entries first, and returns the claims still held.
func releaseStaticSiteDomains(ctx context.Context, tx *sql.Tx, siteName string, keep []string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT domain FROM static_site_domains WHERE static_site_name = ?`, siteName)
	if err != nil {
		return nil, fmt.Errorf("list domain claims: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var current []string
	for rows.Next() {
		var domain string
		if err := rows.Scan(&domain); err != nil {
			return nil, fmt.Errorf("scan domain claim: %w", err)
		}
		current = append(current, domain)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate domain claims: %w", err)
	}
	kept := make(map[string]bool, len(keep))
	for _, domain := range keep {
		kept[domain] = true
	}
	held := make(map[string]bool, len(current))
	for _, domain := range current {
		if kept[domain] {
			held[domain] = true
			continue
		}
		if err := settleDomainWindowsTx(ctx, tx, lastStaticDomain, domain); err != nil {
			return nil, fmt.Errorf("release domain %q: %w", domain, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM static_site_domains WHERE domain = ? AND static_site_name = ?`, domain, siteName); err != nil {
			return nil, fmt.Errorf("release domain %q: %w", domain, err)
		}
	}
	return held, nil
}

// claimStaticSiteDomains is claimServiceDomains's (service.go)
// counterpart for static_site_domains: same replace-the-whole-set
// shape, same shared domainOwner conflict check across both domain
// tables (migrations/0015). Kept claims are not rewritten, since the
// release triggers would drop their settings.
func claimStaticSiteDomains(ctx context.Context, tx *sql.Tx, siteName string, domains []string) error {
	held, err := releaseStaticSiteDomains(ctx, tx, siteName, domains)
	if err != nil {
		return err
	}

	// A site's team is its backing app's team (same name).
	team, err := serviceTeamTx(ctx, tx, siteName, "")
	if err != nil {
		return err
	}
	claimed := make(map[string]bool, len(domains))
	for _, domain := range domains {
		if domain == "" || claimed[domain] {
			continue
		}
		claimed[domain] = true

		owner, found, err := domainOwner(ctx, tx, domain)
		if err != nil {
			return fmt.Errorf("check domain %q availability: %w", domain, err)
		}
		// A site's backing app shares its name and holds the same domains.
		if found && owner != siteName {
			return &ErrDomainTaken{Domain: domain, Owner: owner}
		}
		if err := checkDomainTeam(ctx, tx, domain, team); err != nil {
			return err
		}
		if held[domain] {
			continue
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO static_site_domains (domain, static_site_name) VALUES (?, ?)
		`, domain, siteName); err != nil {
			return fmt.Errorf("claim domain %q: %w", domain, err)
		}
	}
	return nil
}

// ListStaticSites returns every saved static site, ordered by name. The
// ingress controller (internal/reconcile/ingress) calls this on every
// reconcile pass, the same "read fresh, never cached" treatment
// ListDesiredServices already gets.
func (db *DB) ListStaticSites(ctx context.Context) ([]StaticSite, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT name, domains, root_dir, updated_at, owner
		FROM static_sites
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list static sites: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []StaticSite
	for rows.Next() {
		var (
			site        StaticSite
			domainsJSON string
			updatedAt   string
		)
		if err := rows.Scan(&site.Name, &domainsJSON, &site.RootDir, &updatedAt, &site.Owner); err != nil {
			return nil, fmt.Errorf("store: scan static site row: %w", err)
		}
		if err := json.Unmarshal([]byte(domainsJSON), &site.Domains); err != nil {
			return nil, fmt.Errorf("store: unmarshal domains for static site %q: %w", site.Name, err)
		}
		site.UpdatedAt = parseStaticSiteTime(updatedAt)
		out = append(out, site)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate static site rows: %w", err)
	}
	return out, nil
}

// GetStaticSite returns the named static site, or ErrServiceNotFound when
// the app has never published one.
func (db *DB) GetStaticSite(ctx context.Context, name string) (*StaticSite, error) {
	var (
		site        StaticSite
		domainsJSON string
		updatedAt   string
	)
	err := db.reader().QueryRowContext(ctx, `SELECT name, domains, root_dir, updated_at, owner FROM static_sites WHERE name = ?`, name).
		Scan(&site.Name, &domainsJSON, &site.RootDir, &updatedAt, &site.Owner)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrServiceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get static site %q: %w", name, err)
	}
	if err := json.Unmarshal([]byte(domainsJSON), &site.Domains); err != nil {
		return nil, fmt.Errorf("store: unmarshal domains for static site %q: %w", name, err)
	}
	site.UpdatedAt = parseStaticSiteTime(updatedAt)
	return &site, nil
}

func parseStaticSiteTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// DeleteStaticSite removes the site row and its domain claims in one
// transaction, so the ingress route disappears on the next reconcile. It
// returns ErrServiceNotFound when no such site exists.
func (db *DB) DeleteStaticSite(ctx context.Context, name string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete static site %q: begin transaction: %w", name, err)
	}
	defer func() {
		_ = tx.Rollback()
	}()
	// Settles each claim's maintenance entry before the triggers drop it.
	if _, err := releaseStaticSiteDomains(ctx, tx, name, nil); err != nil {
		return fmt.Errorf("store: delete static site %q: %w", name, err)
	}
	// Explicit delete: the FK cascade only fires with foreign_keys enabled.
	if _, err := tx.ExecContext(ctx, `DELETE FROM static_site_domains WHERE static_site_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete static site %q: clear domains: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM static_site_settings WHERE name = ?`, name); err != nil {
		return fmt.Errorf("store: delete static site %q: clear settings: %w", name, err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM static_sites WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("store: delete static site %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete static site %q: rows affected: %w", name, err)
	}
	// Commit the settings delete even for an unpublished app, so a new app of the same name starts clean.
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete static site %q: commit: %w", name, err)
	}
	if n == 0 {
		return ErrServiceNotFound
	}
	return nil
}
