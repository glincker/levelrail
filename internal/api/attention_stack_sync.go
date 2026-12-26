package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kindStackSyncFailed  = "stack_sync_failed"
	kindStackSyncPending = "stack_sync_pending"
	kindStackApproval    = "stack_approval"
)

// stackSyncAttentionItems raises one item per stack whose Git sync fails or holds
// a plan. Only the stable code is shown, never the failure detail or repo text.
func (rt *Router) stackSyncAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 494f53761be0
	sy := rt.stackSyncStore()
	if sy == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	recs, err := sy.ListEnabledStackSyncs(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list stack syncs failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, rec := range recs {
		st := rec.Status
		var kind, title, detail, action string
		switch {
		case st.Code != "":
			kind = kindStackSyncFailed
			title = "Git sync of stack " + rec.StackName + " is failing"
			detail = "The last sync failed with " + st.Code + "."
			action = "Open the stack and read the sync error."
		// With apply on, a pending plan is an approval, which has its own item.
		case st.Pending && !rec.Config.Apply:
			kind = kindStackSyncPending
			title = "Stack " + rec.StackName + " has changes in Git that are not applied"
			detail = fmt.Sprintf("Pending plan: %d to create, %d to update, %d to delete.", st.Counts["create"], st.Counts["update"], st.Counts["delete"])
			action = "Open the stack, review the pending plan and apply it."
		default:
			continue
		}
		if !rt.stillAuthorized(r.Context(), r, AbilityRead, "stack:"+rec.StackName) {
			continue
		}
		it := feedItem(attention.Warning, kind, rec.StackName, detail, map[string]string{"stack": rec.StackName})
		it.Title, it.Action = title, action
		it.Link = "/settings/stacks?stack=" + url.QueryEscape(rec.StackName)
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

// stackApprovalAttentionItems raises one item per stack with a revision waiting
// for approval. It only reads: an expired request is skipped, not failed here.
func (rt *Router) stackApprovalAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	ss := rt.stackStore()
	if ss == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	stacks, err := ss.ListStacks(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list stacks failed", slog.String("error", err.Error()))
		return nil
	}
	limit := rt.stackHistoryLimit(ctx)
	var items []attention.Item
	for _, s := range stacks {
		revs, err := ss.ListStackRevisions(ctx, s.ID, limit)
		if err != nil {
			rt.logger.Warn("api: attention feed: list stack revisions failed", slog.String("name", s.Name), slog.String("error", err.Error()))
			continue
		}
		for _, v := range revs {
			if v.Status != store.StackRevPendingApproval || rt.approvalExpired(ctx, v, now) {
				continue
			}
			if !rt.stillAuthorized(ctx, r, AbilityRead, "stack:"+s.Name) {
				break
			}
			number := strconv.Itoa(v.Number)
			detail := "Revision " + number + " waits for approval until " + rt.approvalExpiry(ctx, v).UTC().Format(time.RFC3339) + "."
			it := feedItem(attention.Warning, kindStackApproval, s.Name, detail, map[string]string{"stack": s.Name, "revision": number})
			it.Title = "Stack " + s.Name + " is waiting for approval"
			it.Action = "Open the revision, review the plan and approve or reject it."
			it.Link = "/settings/stacks?stack=" + url.QueryEscape(s.Name) + "&rev=" + number
			it.Class = attention.ClassIncident
			items = append(items, it)
			break
		}
	}
	return items
}
