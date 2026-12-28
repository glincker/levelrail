package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// domainOwner looks up domain across every table that can claim a
// hostname: service_domains (container services, migrations/0012) and
// static_site_domains (static sites, migrations/0015). Both
// claimServiceDomains (service.go) and claimStaticSiteDomains
// (static_site.go) call this before claiming a domain, so a container
// service and a static site can never end up routing the same hostname,
// the same conflict migrations/0012 closed within desired_services
// alone, now closed across both desired-state tables.
//
// Returns ("", false, nil) if domain is unclaimed anywhere.
func domainOwner(ctx context.Context, tx *sql.Tx, domain string) (owner string, found bool, err error) {
	if err := tx.QueryRowContext(ctx, `SELECT service_name FROM service_domains WHERE domain = ?`, domain).Scan(&owner); err == nil {
		return owner, true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("check service_domains for %q: %w", domain, err)
	}

	if err := tx.QueryRowContext(ctx, `SELECT static_site_name FROM static_site_domains WHERE domain = ?`, domain).Scan(&owner); err == nil {
		return owner, true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("check static_site_domains for %q: %w", domain, err)
	}

	var held string
	if err := tx.QueryRowContext(ctx, `SELECT domain FROM standalone_domains WHERE domain = ?`, domain).Scan(&held); err == nil {
		return StandaloneDomainOwner, true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("check standalone_domains for %q: %w", domain, err)
	}

	if err := tx.QueryRowContext(ctx, `SELECT domain FROM parked_domains WHERE domain = ?`, domain).Scan(&held); err == nil {
		return ParkedDomainOwner, true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("check parked_domains for %q: %w", domain, err)
	}

	return foldedDomainOwner(ctx, tx, domain)
}

// CanonicalDomain is the form the proxy routes: A-labels, lowercase, no
// trailing dot. Values the validator rejects are only case and dot folded.
func CanonicalDomain(domain string) string {
	if c, err := spec.ValidateAppDomain(domain); err == nil {
		return c
	}
	return strings.TrimSuffix(strings.ToLower(domain), ".")
}

// foldedDomainOwner compares canonical forms, which SQL cannot compute, and
// leaves stored spellings alone. Exact claims are looked up first.
func foldedDomainOwner(ctx context.Context, tx *sql.Tx, domain string) (owner string, found bool, err error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT service_name, domain FROM service_domains
		UNION ALL SELECT static_site_name, domain FROM static_site_domains
		UNION ALL SELECT ?, domain FROM standalone_domains
		UNION ALL SELECT ?, domain FROM parked_domains`,
		StandaloneDomainOwner, ParkedDomainOwner)
	if err != nil {
		return "", false, fmt.Errorf("check claimed spellings of %q: %w", domain, err)
	}
	defer func() { _ = rows.Close() }()
	want := CanonicalDomain(domain)
	for rows.Next() {
		var name, held string
		if err := rows.Scan(&name, &held); err != nil {
			return "", false, fmt.Errorf("check claimed spellings of %q: %w", domain, err)
		}
		if CanonicalDomain(held) == want {
			return name, true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", false, fmt.Errorf("check claimed spellings of %q: %w", domain, err)
	}
	return "", false, nil
}

// DomainAppOwnerOf names the app that serves domain through service_domains
// only. Static sites, standalone and parked claims are not apps, so they never
// resolve here, even when a static site shares an app's name.
func (db *DB) DomainAppOwnerOf(ctx context.Context, domain string) (app string, found bool, err error) {
	if err := db.QueryRowContext(ctx, `SELECT service_name FROM service_domains WHERE domain = ?`, domain).Scan(&app); err == nil {
		return app, true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("store: domain app owner %q: %w", domain, err)
	}
	return "", false, nil
}
