package api

import (
	"context"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// ssoTeamSyncer is the optional store surface for mapped teams; stores without it skip team sync.
type ssoTeamSyncer interface {
	SyncSSOMappedTeams(ctx context.Context, userID string, desired []string) (added, removed []string, err error)
}

// ssoMappedTeamIDs returns the teams of every mapping whose group the user is in.
func ssoMappedTeamIDs(groups []string, mappings []store.SSOGroupMapping) []string {
	// ref: 804e24625b17
	member := make(map[string]bool, len(groups))
	for _, g := range groups {
		member[strings.ToLower(strings.TrimSpace(g))] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, m := range mappings {
		if !member[strings.ToLower(strings.TrimSpace(m.Group))] {
			continue
		}
		for _, t := range m.TeamIDs {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// syncSSOTeams joins the user to the mapped teams of their groups and leaves the ones whose
// mapping is gone. A failure is logged, never blocks the sign-in: team access is additive.
func (rt *Router) syncSSOTeams(ctx context.Context, userID string, groups []string) {
	syncer, ok := rt.sso.(ssoTeamSyncer)
	if !ok || userID == "" {
		return
	}
	mappings, err := rt.sso.ListSSOGroupMappings(ctx)
	if err != nil {
		rt.logger.Warn("api: sso team sync: list mappings failed", slog.String("error", err.Error()))
		return
	}
	if _, _, err := syncer.SyncSSOMappedTeams(ctx, userID, ssoMappedTeamIDs(groups, mappings)); err != nil {
		rt.logger.Warn("api: sso team sync failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
}
