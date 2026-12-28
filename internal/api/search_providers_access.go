package api

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"

	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// searchPrefixToken carries the owner user id in Name; empty for a system token.
	searchPrefixToken = "searchtoken:"
	// searchPrefixApproval carries the approval id in Name.
	searchPrefixApproval = "searchapproval:"
	// searchNoOwner stands for a token no user owns: the index needs a name, and only a root matches it.
	searchNoOwner = "-"
)

// Name only: abilities, networks and hashes are never indexed.
func (rt *Router) tokenSearchDocs(ctx context.Context) ([]search.Doc, error) {
	// ref: 4408c0483039
	if rt.tokens == nil {
		return nil, nil
	}
	list, err := rt.tokens.ListAPITokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	out := make([]search.Doc, 0, len(list))
	for _, t := range list {
		if t.Name == "" {
			continue
		}
		out = append(out, search.Doc{
			Ref: "token:" + t.ID, Kind: search.KindToken, Title: searchSafeTitle(t.Name), Body: "API token",
			Prefix: searchPrefixToken, Name: cmp.Or(t.OwnerUserID, searchNoOwner), Ability: AbilityRead, Href: "/settings/tokens",
		})
	}
	return out, nil
}

// Pending requests only; decided history stays on the approvals page.
func (rt *Router) approvalSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.deployApprovals == nil {
		return nil, nil
	}
	list, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "")
	if err != nil {
		return nil, fmt.Errorf("list deploy approvals: %w", err)
	}
	out := make([]search.Doc, 0, len(list))
	for _, a := range list {
		out = append(out, search.Doc{
			Ref: "approval:" + a.ID, Kind: search.KindApproval, Title: "Approval for " + a.ServiceName,
			Body: searchSafeTitle(a.Action + " " + a.RequestedByName), UpdatedAt: parseStoreTime(a.CreatedAt),
			Prefix: searchPrefixApproval, Name: a.ID, Ability: AbilityRead, Href: "/approvals",
		})
	}
	return out, nil
}

// tokenAllowed is the token list's rule: a user sees their own, an instance root sees all.
func (a *searchAuthorizer) tokenAllowed(owner string) bool {
	if owner != searchNoOwner && a.caller.principalType == store.PrincipalTypeUser && a.caller.principalID == owner {
		return true
	}
	return !a.tenant() && !a.rt.callerIsAgentOrLink(a.r) && hasAbility(a.abilities, AbilityRoot)
}

// approvalAllowed applies the approval list's own predicate, resolved once per request.
func (a *searchAuthorizer) approvalAllowed(id string) bool {
	a.approvalsOnce.Do(func() {
		if a.rt.deployApprovals == nil {
			return
		}
		canSee, err := a.rt.approvalVisibilityFilter(a.r)
		if err != nil {
			a.rt.logger.Warn("api: search: resolve approval visibility failed", slog.String("error", err.Error()))
			return
		}
		list, err := a.rt.deployApprovals.ListDeployApprovals(a.r.Context(), store.DeployApprovalStatusPending, "")
		if err != nil {
			a.rt.logger.Warn("api: search: list approvals failed", slog.String("error", err.Error()))
			return
		}
		a.approvals = make(map[string]bool, len(list))
		for _, x := range list {
			a.approvals[x.ID] = canSee(x)
		}
	})
	return a.approvals[id]
}
