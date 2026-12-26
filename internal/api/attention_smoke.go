package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// smokeAttentionItems raises one item per app whose running release failed its
// smoke checks, until a manual run passes or another release ships.
func (rt *Router) smokeAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 30384347b544
	if rt.deployGate == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	p, ok := rt.deployAttempts.(deployAttemptPager)
	if !ok {
		return nil
	}
	var items []attention.Item
	for _, name := range rt.attentionAppNames(r) {
		id, err := p.NewestSucceededDeployAttemptID(ctx, name)
		if err != nil {
			rt.logger.Warn("api: attention feed: newest deploy failed", slog.String("error", err.Error()), slog.String("name", name))
			continue
		}
		if id == "" {
			continue
		}
		runs, err := rt.deployGate.ListSmokeRuns(ctx, id)
		if err != nil {
			rt.logger.Warn("api: attention feed: list smoke runs failed", slog.String("error", err.Error()), slog.String("name", name))
			continue
		}
		run, failed := failedSmokeRun(runs)
		if !failed {
			continue
		}
		check, detail := "", run.Message
		for _, res := range run.Results {
			if res.Outcome != store.SmokeFailed {
				continue
			}
			check = res.Path
			detail = "Check " + res.Path + " expected " + res.Expected
			if res.Code != 0 {
				detail += ", got " + strconv.Itoa(res.Code)
			}
			if res.Error != "" {
				detail += ": " + res.Error
			}
			detail += "."
			break
		}
		it := feedItem(attention.Warning, attention.KindSmokeFailed, name, secretmask.Mask(detail), map[string]string{
			"app": name, "deploy_id": id, "check": check,
		})
		it.Title = "Smoke checks failed for " + name
		it.Action = "Open the deploy, read the checks and roll back if the release is broken."
		it.Link = "/apps/" + url.PathEscape(name) + "/deploys/" + url.PathEscape(id) + "/logs"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

// failedSmokeRun picks the run that counts (runs come automatic first): a manual
// one replaces it unless it was skipped, which says nothing about the release.
func failedSmokeRun(runs []store.DeploySmokeRun) (store.DeploySmokeRun, bool) {
	var last store.DeploySmokeRun
	for _, run := range runs {
		if run.Status != store.SmokeSkipped {
			last = run
		}
	}
	return last, last.Status == store.SmokeFailed
}
