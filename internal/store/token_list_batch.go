package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Batch reads for the token list, so it costs a fixed number of queries.
// Invalid rows are skipped, matching how the per-token getters read for display.

// ListPrincipalIDsWithPolicies returns the principals of one type that have a policy attached.
func (db *DB) ListPrincipalIDsWithPolicies(ctx context.Context, principalType string) (map[string]bool, error) {
	// ref: c510938f461e
	out := map[string]bool{}
	err := db.scanEach(ctx, `SELECT a.principal_id FROM iam_policy_attachments a
		JOIN iam_policies p ON p.id = a.policy_id WHERE a.principal_type = ?`,
		func(rows *sql.Rows) error {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out[id] = true
			return nil
		}, principalType)
	if err != nil {
		return nil, fmt.Errorf("store: list principals with policies: %w", err)
	}
	return out, nil
}

// ListAPITokenScopes returns every team scope by token id.
func (db *DB) ListAPITokenScopes(ctx context.Context) (map[string]APITokenScope, error) {
	out := map[string]APITokenScope{}
	err := db.scanEach(ctx, `SELECT token_id, team_id, project_id, role FROM api_token_scopes`, func(rows *sql.Rows) error {
		var s APITokenScope
		if err := rows.Scan(&s.TokenID, &s.TeamID, &s.ProjectID, &s.Role); err != nil {
			return nil //nolint:nilerr // unreadable rows display as unscoped
		}
		out[s.TokenID] = s
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: list token scopes: %w", err)
	}
	return out, nil
}

// ListAPITokenSiteScopes returns every site scope by token id.
func (db *DB) ListAPITokenSiteScopes(ctx context.Context) (map[string]APITokenSiteScope, error) {
	out := map[string]APITokenSiteScope{}
	err := db.scanEach(ctx, `SELECT token_id, site_name FROM api_token_site_scopes`, func(rows *sql.Rows) error {
		var s APITokenSiteScope
		if err := rows.Scan(&s.TokenID, &s.SiteName); err == nil && s.SiteName != "" {
			out[s.TokenID] = s
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: list token site scopes: %w", err)
	}
	return out, nil
}

// ListAPITokenStackScopes returns every stack scope by token id.
func (db *DB) ListAPITokenStackScopes(ctx context.Context) (map[string]APITokenStackScope, error) {
	out := map[string]APITokenStackScope{}
	err := db.scanEach(ctx, `SELECT token_id, stack_id, verbs FROM api_token_stack_scopes`, func(rows *sql.Rows) error {
		var s APITokenStackScope
		var verbs string
		if err := rows.Scan(&s.TokenID, &s.StackID, &verbs); err != nil {
			return nil //nolint:nilerr // unreadable rows display as unscoped
		}
		s.Verbs = strings.Split(verbs, ",")
		if s.StackID != "" && ValidStackVerbs(s.Verbs) {
			out[s.TokenID] = s
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: list token stack scopes: %w", err)
	}
	return out, nil
}

func (db *DB) scanEach(ctx context.Context, query string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
