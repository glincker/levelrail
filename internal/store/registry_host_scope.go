package store

import "context"

// ProjectOrgLookup is the optional project to team lookup *DB provides.
type ProjectOrgLookup interface {
	GetProjectOrganizationID(ctx context.Context, projectID string) (string, error)
}

var _ ProjectOrgLookup = (*DB)(nil)

// RegistryHostMatchAllowed keeps instance-owned credentials away from team-scoped apps: host matching
// applies only to apps with no project or a project in the default team. Unresolvable scope skips it.
func RegistryHostMatchAllowed(ctx context.Context, src ProjectOrgLookup, projectID string) bool {
	// ref: 2ab3fc641e5d
	if projectID == "" {
		return true
	}
	if src == nil {
		return false
	}
	team, err := src.GetProjectOrganizationID(ctx, projectID)
	if err != nil {
		return false
	}
	return team == "" || team == DefaultTeamID
}
