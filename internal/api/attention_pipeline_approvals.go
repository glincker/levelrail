package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// pipelineApprovalAttentionItems lists runs waiting at an unexpired gate, with the pipeline overview's visibility.
func (rt *Router) pipelineApprovalAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 77f3b23a8039
	ov, ok := rt.pipelineStore.(PipelineOverviewStore)
	if !ok || rt.apps == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	rows, err := ov.ListPipelineRunRows(ctx, store.PipelineRunFilter{Status: store.PipelineStatusWaitingApproval, Limit: overviewMaxLimit})
	if err != nil {
		rt.logger.Warn("api: attention feed: list waiting pipeline runs failed", slog.String("error", err.Error()))
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	visible, err := rt.hubQueueAccess(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: pipeline visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, row := range rows {
		if row.PendingApprovalID == 0 || !visible.canSee(row.AppName) {
			continue
		}
		gates, err := rt.pipelineStore.ListPipelineApprovals(ctx, row.ID)
		if err != nil {
			rt.logger.Warn("api: attention feed: list pipeline approvals failed", slog.String("run_id", row.ID), slog.String("error", err.Error()))
			continue
		}
		for _, g := range gates {
			if g.ID != row.PendingApprovalID || (g.ExpiresAt != nil && !now.Before(*g.ExpiresAt)) {
				continue
			}
			number := strconv.Itoa(row.Number)
			it := feedItem(attention.Warning, attention.KindPipelineApproval, row.ID,
				"Run "+number+" of "+row.PipelineName+" is paused until someone approves it.",
				map[string]string{
					"name": row.AppName, "pipeline": row.PipelineName, "number": number,
					"run": row.ID, "approval": strconv.FormatInt(g.ID, 10),
				})
			it.Title = "Pipeline approval waiting for " + row.AppName
			it.Action = "Open the run and approve or reject it."
			it.Link = "/apps/" + url.PathEscape(row.AppName) + "/pipelines/runs/" + url.PathEscape(row.ID)
			it.Class = attention.ClassIncident
			items = append(items, it)
		}
	}
	return items
}
