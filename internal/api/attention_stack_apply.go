package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

// stackApplyAttentionItems raises one item per stack whose newest revision
// failed or half applied. Error text stays on the revision page.
func (rt *Router) stackApplyAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: b89d72593000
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
	synced := rt.stacksWithFailingApplySync(r)
	var items []attention.Item
	for _, s := range stacks {
		if synced[s.ID] {
			continue
		}
		revs, err := ss.ListStackRevisions(ctx, s.ID, 1)
		if err != nil {
			rt.logger.Warn("api: attention feed: list stack revisions failed", slog.String("name", s.Name), slog.String("error", err.Error()))
			continue
		}
		if len(revs) == 0 || !stackApplyFailed(revs[0]) || !rt.stillAuthorized(ctx, r, AbilityRead, "stack:"+s.Name) {
			continue
		}
		v := revs[0]
		number := strconv.Itoa(v.Number)
		detail := "Revision " + number + " did not apply."
		if first := firstFailedResource(v.ResultJSON); first != "" {
			detail = "Revision " + number + " did not apply: " + first + " failed."
		}
		it := feedItem(attention.Warning, attention.KindStackApplyFailed, s.Name, detail, map[string]string{"stack": s.Name, "revision": number})
		it.Title = "Stack " + s.Name + " failed to apply"
		it.Action = "Open the revision, read the reason, then apply a fix or roll back."
		it.Link = "/settings/stacks?stack=" + url.QueryEscape(s.Name) + "&rev=" + number
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

// stacksWithFailingApplySync lists stacks the sync item already reports.
func (rt *Router) stacksWithFailingApplySync(r *http.Request) map[string]bool {
	sy := rt.stackSyncStore()
	if sy == nil {
		return nil
	}
	recs, err := sy.ListEnabledStackSyncs(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list stack syncs failed", slog.String("error", err.Error()))
		return nil
	}
	out := map[string]bool{}
	for _, rec := range recs {
		if rec.Config.Apply && rec.Status.Code != "" {
			out[rec.StackID] = true
		}
	}
	return out
}

// A rejected, superseded or expired approval never ran, so it is not a failure.
func stackApplyFailed(v store.StackRevisionRecord) bool {
	if v.Status != store.StackRevFailed && v.Status != store.StackRevPartial {
		return false
	}
	return !revisionRejected(v.ResultJSON) && !revisionSuperseded(v) && !bytes.Equal(v.ResultJSON, expiredResult())
}

// firstFailedResource reads either stored shape: a bare apply result or one
// wrapped next to an error.
func firstFailedResource(raw []byte) string {
	var stored struct {
		iac.ApplyResult
		Result *iac.ApplyResult `json:"result"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &stored) != nil {
		return ""
	}
	results := stored.Results
	if stored.Result != nil {
		results = stored.Result.Results
	}
	for _, it := range results {
		if it.Status == "failed" {
			return string(it.Kind) + " " + it.Name
		}
	}
	return ""
}
