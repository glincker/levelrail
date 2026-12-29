package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// DomainReleaseHoldKey is the runtime setting for how long a released app
// domain stays reserved for the team that released it; 0 turns the hold off.
const DomainReleaseHoldKey = "domains.release_hold"

// defaultDomainReleaseHold must match the registered default of DomainReleaseHoldKey.
const defaultDomainReleaseHold = 24 * time.Hour

// otherTeamOwner is the owner shown when a name belongs to another team, so
// the refusal does not reveal that team's app names.
const otherTeamOwner = "another team"

// Reasons an ErrDomainTaken carries besides another app holding the name.
const (
	DomainTakenByPlatform = "platform"
	DomainTakenByTeam     = "team"
	DomainTakenHeld       = "held"
)

// ErrWildcardNeedsRoot refuses a new wildcard claim by a caller without root.
type ErrWildcardNeedsRoot struct{ Domain string }

func (e *ErrWildcardNeedsRoot) Error() string {
	return fmt.Sprintf("store: only a root user can add the wildcard domain %q", e.Domain)
}

type claimCallerKey struct{}

type claimCaller struct {
	isRoot  func() bool
	project string
}

// WithDomainClaimCaller marks ctx as a request from a signed-in caller. isRoot
// is asked once, only when a claim needs it. Unmarked contexts are internal and trusted.
func WithDomainClaimCaller(ctx context.Context, isRoot func() bool, projectHint string) context.Context {
	return context.WithValue(ctx, claimCallerKey{}, claimCaller{isRoot: sync.OnceValue(isRoot), project: projectHint})
}

type claimProjectKey struct{}

// WithDomainClaimProject names the project a new app is about to join when
// the save itself carries none, so its first claim is checked against that team.
func WithDomainClaimProject(ctx context.Context, projectID string) context.Context {
	if projectID == "" {
		return ctx
	}
	return context.WithValue(ctx, claimProjectKey{}, projectID)
}

// PlatformHostsFunc lists the hosts the platform serves itself, lowercased
// host to a label naming the owner, as in "the built-in registry".
type PlatformHostsFunc func(context.Context) (map[string]string, error)

type platformHostsKey struct{}

// WithPlatformHosts lets an app save refuse platform hosts. The list is
// resolved before the claim transaction opens, so no read waits on its lock.
func WithPlatformHosts(ctx context.Context, fn PlatformHostsFunc) context.Context {
	return context.WithValue(ctx, platformHostsKey{}, fn)
}

// resolvePlatformHosts must run before BeginTx; a read error refuses the claim.
func resolvePlatformHosts(ctx context.Context) (map[string]string, error) {
	fn, _ := ctx.Value(platformHostsKey{}).(PlatformHostsFunc)
	if fn == nil {
		return nil, nil
	}
	hosts, err := fn(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: read platform hosts: %w", err)
	}
	return hosts, nil
}

func claimCallerFrom(ctx context.Context) (c claimCaller, known bool) {
	c, known = ctx.Value(claimCallerKey{}).(claimCaller)
	return c, known
}

// claimMayAddWildcard is false only for a signed-in caller without root.
func claimMayAddWildcard(ctx context.Context) bool {
	c, known := claimCallerFrom(ctx)
	return !known || (c.isRoot != nil && c.isRoot())
}

// claimOverridesHold is true only for a signed-in root caller.
func claimOverridesHold(ctx context.Context) bool {
	c, known := claimCallerFrom(ctx)
	return known && c.isRoot != nil && c.isRoot()
}

// serviceTeamTx returns the team owning serviceName through its project, or
// through a project hint while the app has no project yet (create assigns it after the save).
func serviceTeamTx(ctx context.Context, tx *sql.Tx, serviceName, projectHint string) (string, error) {
	var project sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT project_id FROM desired_services WHERE name = ?`, serviceName).Scan(&project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("team of service %q: %w", serviceName, err)
	}
	if project.String == "" {
		project.String = projectHint
	}
	return projectTeamTx(ctx, tx, project.String)
}

// projectTeamTx maps a project to its team; the request scope stands in when projectID is empty.
func projectTeamTx(ctx context.Context, tx *sql.Tx, projectID string) (string, error) {
	if projectID == "" {
		projectID, _ = ctx.Value(claimProjectKey{}).(string)
	}
	if projectID == "" {
		if c, ok := claimCallerFrom(ctx); ok {
			projectID = c.project
		}
	}
	if projectID == "" {
		return DefaultTeamID, nil
	}
	var team string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(org_id, '`+DefaultTeamID+`') FROM projects WHERE id = ?`, projectID).Scan(&team)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultTeamID, nil
	}
	if err != nil {
		return "", fmt.Errorf("team of project %q: %w", projectID, err)
	}
	return team, nil
}

// domainReleaseHoldTx reads the hold window live, so a saved change applies
// on the next claim. The store cannot import runtimesettings, hence the direct read.
func domainReleaseHoldTx(ctx context.Context, tx *sql.Tx) time.Duration {
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM runtime_settings WHERE key = ?`, DomainReleaseHoldKey).Scan(&raw); err != nil {
		return defaultDomainReleaseHold
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || d < 0 {
		return defaultDomainReleaseHold
	}
	return d
}

// instanceDomainsTx returns the dashboard and apps base domains, under which
// a wildcard claim never fences other teams out.
func instanceDomainsTx(ctx context.Context, tx *sql.Tx) ([]string, error) {
	var primary, base sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT primary_domain, apps_base_domain FROM ingress_settings LIMIT 1`).Scan(&primary, &base)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read ingress settings: %w", err)
	}
	return []string{CanonicalDomain(primary.String), CanonicalDomain(base.String)}, nil
}

func underDomain(name, parent string) bool {
	return parent != "" && (name == parent || strings.HasSuffix(name, "."+parent))
}

// checkNewServiceDomain runs the rules a newly added app domain must pass on
// every write path: not the dashboard host, wildcard only for root, team rules.
func checkNewServiceDomain(ctx context.Context, tx *sql.Tx, domain, team string, platform map[string]string) error {
	// Read in this tx: a lookup through another connection would wait on the write lock.
	instance, err := instanceDomainsTx(ctx, tx)
	if err != nil {
		return fmt.Errorf("check platform hosts for %q: %w", domain, err)
	}
	name := CanonicalDomain(domain)
	if instance[0] != "" && name == instance[0] {
		return &ErrDomainTaken{Domain: domain, Owner: "the dashboard (primary domain)", Reason: DomainTakenByPlatform}
	}
	for host, owner := range platform {
		if CanonicalDomain(host) == name {
			return &ErrDomainTaken{Domain: domain, Owner: owner, Reason: DomainTakenByPlatform}
		}
	}
	if strings.HasPrefix(name, "*.") && !claimMayAddWildcard(ctx) {
		return &ErrWildcardNeedsRoot{Domain: domain}
	}
	return checkDomainTeam(ctx, tx, domain, team)
}

// checkDomainTeam refuses a claim by team on a name another team holds: a
// wildcard it claimed above the name, or a name it released inside the hold
// window (root may hand a held name over). Rows without a team never refuse.
func checkDomainTeam(ctx context.Context, tx *sql.Tx, domain, team string) error {
	name := CanonicalDomain(domain)
	instance, err := instanceDomainsTx(ctx, tx)
	if err != nil {
		return fmt.Errorf("check domain %q: %w", domain, err)
	}
	wildcards, err := wildcardTeamsTx(ctx, tx)
	if err != nil {
		return fmt.Errorf("check wildcards above %q: %w", domain, err)
	}
	labels := strings.Split(name, ".")
	for i := 1; i+2 <= len(labels); i++ {
		parent := strings.Join(labels[i:], ".")
		wild := "*." + parent
		if wild == name || underDomain(parent, instance[0]) || underDomain(parent, instance[1]) {
			continue
		}
		for _, owner := range wildcards[wild] {
			if owner != team {
				return &ErrDomainTaken{Domain: domain, Owner: otherTeamOwner, Reason: DomainTakenByTeam}
			}
		}
	}

	hold := domainReleaseHoldTx(ctx, tx)
	if hold <= 0 || claimOverridesHold(ctx) {
		return nil
	}
	releases, err := releasedSpellingsTx(ctx, tx, name)
	if err != nil {
		return fmt.Errorf("check release hold of %q: %w", domain, err)
	}
	for _, r := range releases {
		if r.team != team && time.Since(time.Unix(r.at, 0)) < hold {
			return &ErrDomainTaken{Domain: domain, Owner: otherTeamOwner, Reason: DomainTakenHeld}
		}
	}
	return nil
}

// wildcardTeamsTx maps each claimed wildcard, in canonical form, to its teams.
func wildcardTeamsTx(ctx context.Context, tx *sql.Tx) (map[string][]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT domain, team_id FROM service_domains WHERE domain LIKE '*.%' AND team_id IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("list wildcard claims: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var domain, team string
		if err := rows.Scan(&domain, &team); err != nil {
			return nil, fmt.Errorf("scan wildcard claim: %w", err)
		}
		out[CanonicalDomain(domain)] = append(out[CanonicalDomain(domain)], team)
	}
	return out, rows.Err()
}

type releasedSpelling struct {
	domain, team string
	at           int64
}

// releasedSpellingsTx returns the release holds whose canonical form is name.
func releasedSpellingsTx(ctx context.Context, tx *sql.Tx, name string) ([]releasedSpelling, error) {
	rows, err := tx.QueryContext(ctx, `SELECT domain, team_id, released_at FROM released_domains`)
	if err != nil {
		return nil, fmt.Errorf("list released domains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []releasedSpelling
	for rows.Next() {
		var r releasedSpelling
		if err := rows.Scan(&r.domain, &r.team, &r.at); err != nil {
			return nil, fmt.Errorf("scan released domain: %w", err)
		}
		if CanonicalDomain(r.domain) == name {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// clearReleaseHoldTx drops every spelling of a claimed name's release hold.
func clearReleaseHoldTx(ctx context.Context, tx *sql.Tx, domain string) error {
	releases, err := releasedSpellingsTx(ctx, tx, CanonicalDomain(domain))
	if err != nil {
		return err
	}
	for _, r := range releases {
		if _, err := tx.ExecContext(ctx, `DELETE FROM released_domains WHERE domain = ?`, r.domain); err != nil {
			return fmt.Errorf("delete release hold: %w", err)
		}
	}
	return nil
}
