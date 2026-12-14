package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// SyncSSOMappedTeams makes the user a viewer of every desired team and drops the memberships
// an earlier sync added that no mapping asks for now. Memberships it did not add, or that an admin
// raised above viewer, are never touched.
func (db *DB) SyncSSOMappedTeams(ctx context.Context, userID string, desired []string) (added, removed []string, err error) {
	// ref: c21b90c3b197
	tracked, err := db.ssoMappedTeams(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	for _, team := range desired {
		if _, err := db.TeamMemberRole(ctx, team, userID); err == nil {
			continue
		} else if !errors.Is(err, ErrTeamMemberNotFound) {
			return added, removed, err
		}
		if _, err := db.GetOrganization(ctx, team); errors.Is(err, ErrOrganizationNotFound) {
			continue
		} else if err != nil {
			return added, removed, err
		}
		if err := db.AddTeamMember(ctx, team, userID, TeamRoleViewer); err != nil && !errors.Is(err, ErrTeamMemberExists) {
			return added, removed, err
		}
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO sso_mapped_memberships (user_id, team_id) VALUES (?, ?)`, userID, team); err != nil {
			return added, removed, fmt.Errorf("store: track mapped membership: %w", err)
		}
		added = append(added, team)
	}
	for _, team := range tracked {
		if slices.Contains(desired, team) {
			continue
		}
		role, rerr := db.TeamMemberRole(ctx, team, userID)
		if rerr == nil && role == TeamRoleViewer {
			if err := db.RemoveTeamMember(ctx, team, userID); err != nil && !errors.Is(err, ErrTeamMemberNotFound) {
				return added, removed, err
			}
			removed = append(removed, team)
		} else if rerr != nil && !errors.Is(rerr, ErrTeamMemberNotFound) {
			return added, removed, rerr
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM sso_mapped_memberships WHERE user_id = ? AND team_id = ?`, userID, team); err != nil {
			return added, removed, fmt.Errorf("store: untrack mapped membership: %w", err)
		}
	}
	return added, removed, nil
}

func (db *DB) ssoMappedTeams(ctx context.Context, userID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT team_id FROM sso_mapped_memberships WHERE user_id = ? ORDER BY team_id`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list mapped memberships: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("store: scan mapped membership: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// untrackMappedMembership drops the sync marker so a hand-made membership is never removed by a later sync.
func (db *DB) untrackMappedMembership(ctx context.Context, teamID, userID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM sso_mapped_memberships WHERE user_id = ? AND team_id = ?`, userID, teamID); err != nil {
		return fmt.Errorf("store: untrack mapped membership: %w", err)
	}
	return nil
}
