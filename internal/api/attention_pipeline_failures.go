package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kindPipelineFailed = "pipeline_failed"
	// Days a failure stays on Status; 0 or unset keeps it until the next success.
	keyPipelineFailureNoticeDays = "pipeline.failure_notice_days"
)

type pipelineFailureStore interface {
	ListPipelines(ctx context.Context, app string) ([]store.Pipeline, error)
	LatestPipelineRuns(ctx context.Context, ids []string) (map[string]store.PipelineRun, error)
	ListPipelineRunRows(ctx context.Context, f store.PipelineRunFilter) ([]store.PipelineRunRow, error)
}

// unattendedTrigger reports whether nobody is watching a run of this kind; pull request authors already see the commit status.
func unattendedTrigger(kind string) bool {
	// ref: 81b489f72e96
	return kind == pipeline.TriggerSchedule || kind == pipeline.TriggerPush || kind == pipeline.TriggerTag
}

// lastUnclearedFailure walks newest first: any success clears, cancelled (superseded) and unfinished runs say nothing.
func lastUnclearedFailure(rows []store.PipelineRunRow) (store.PipelineRunRow, bool) {
	for _, row := range rows {
		switch {
		case row.Status == store.PipelineStatusSucceeded:
			return store.PipelineRunRow{}, false
		case row.Status == store.PipelineStatusFailed && unattendedTrigger(row.TriggerKind):
			return row, true
		}
	}
	return store.PipelineRunRow{}, false
}

// pipelineFailureAttentionItems raises one item per enabled pipeline whose unattended run failed and has not passed since.
func (rt *Router) pipelineFailureAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	ps, ok := rt.pipelineStore.(pipelineFailureStore)
	if !ok || rt.apps == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	warn := func(msg string, err error) {
		rt.logger.Warn("api: attention feed: "+msg, slog.String("error", err.Error()))
	}
	pipes, err := ps.ListPipelines(ctx, "")
	if err != nil {
		warn("list pipelines failed", err)
		return nil
	}
	if len(pipes) == 0 {
		return nil
	}
	ids := make([]string, 0, len(pipes))
	for _, p := range pipes {
		ids = append(ids, p.ID)
	}
	latest, err := ps.LatestPipelineRuns(ctx, ids)
	if err != nil {
		warn("latest pipeline runs failed", err)
		return nil
	}
	visible, err := rt.hubQueueAccess(r)
	if err != nil {
		warn("pipeline visibility failed", err)
		return nil
	}
	maxDays := 0
	if rt.runtimeSettings != nil {
		maxDays = rt.runtimeSettings.Int(ctx, keyPipelineFailureNoticeDays)
	}
	var items []attention.Item
	for _, p := range pipes {
		last, ran := latest[p.ID]
		if !p.Enabled || !ran || last.Status == store.PipelineStatusSucceeded || !visible.canSee(p.AppName) {
			continue
		}
		rows, err := ps.ListPipelineRunRows(ctx, store.PipelineRunFilter{App: p.AppName, Pipeline: p.Name, Limit: overviewDefaultLimit})
		if err != nil {
			warn("list pipeline runs failed", err)
			continue
		}
		row, failed := lastUnclearedFailure(rows)
		if !failed {
			continue
		}
		at := row.CreatedAt
		if row.FinishedAt != nil {
			at = *row.FinishedAt
		}
		if maxDays > 0 && now.Sub(at) > time.Duration(maxDays)*24*time.Hour {
			continue
		}
		number := strconv.Itoa(row.Number)
		it := feedItem(attention.Warning, kindPipelineFailed, p.ID,
			"Run "+number+" of "+p.Name+" failed and no run has passed since.",
			map[string]string{"name": p.AppName, "pipeline": p.Name, "number": number, "runId": row.ID})
		it.Title = "Pipeline failed for " + p.AppName
		it.Action = "Open the run to see why, then run it again."
		it.Link = "/apps/" + url.PathEscape(p.AppName) + "/pipelines/runs/" + url.PathEscape(row.ID)
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
