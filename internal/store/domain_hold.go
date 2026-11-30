package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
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

// serviceTeamTx returns the team owning serviceName through its project, or
// through projectHint while the app has no project yet (create assigns it after the save).
func serviceTeamTx(ctx context.Context, tx *sql.Tx, serviceName, projectHint string) (string, error) {
	var project sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT project_id FROM desired_services WHERE name = ?`, serviceName).Scan(&project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("team of service %q: %w", serviceName, err)
	}
	if project.String == "" {
		project.String = projectHint
	}
	if project.String == "" {
		return DefaultTeamID, nil
	}
	var team string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(org_id, '`+DefaultTeamID+`') FROM projects WHERE id = ?`, project.String).Scan(&team)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultTeamID, nil
	}
	if err != nil {
		return "", fmt.Errorf("team of service %q: %w", serviceName, err)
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

// checkDomainTeam refuses a claim by team on a name another team holds:
// a parent name it claimed, or a name it released inside the hold window.
// Rows without a recorded team never refuse, so single-team installs are unchanged.
func checkDomainTeam(ctx context.Context, tx *sql.Tx, domain, team string) error {
	labels := strings.Split(domain, ".")
	for i := 1; i+2 <= len(labels); i++ {
		parent := strings.Join(labels[i:], ".")
		var owner sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT team_id FROM service_domains WHERE domain = ?`, parent).Scan(&owner)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check parent %q of %q: %w", parent, domain, err)
		}
		if owner.Valid && owner.String != team {
			return &ErrDomainTaken{Domain: domain, Owner: otherTeamOwner}
		}
	}

	hold := domainReleaseHoldTx(ctx, tx)
	if hold <= 0 {
		return nil
	}
	var holder string
	var releasedAt int64
	err := tx.QueryRowContext(ctx, `SELECT team_id, released_at FROM released_domains WHERE domain = ?`, domain).Scan(&holder, &releasedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check release hold of %q: %w", domain, err)
	}
	if holder != team && time.Since(time.Unix(releasedAt, 0)) < hold {
		return &ErrDomainTaken{Domain: domain, Owner: otherTeamOwner, Held: true}
	}
	return nil
}
