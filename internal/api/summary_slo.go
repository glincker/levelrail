package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

const sloSummaryTopApps = 20

// sloRuleLister is satisfied by *alerting.DB; asserted so AlertRules fakes keep compiling.
type sloRuleLister interface {
	ListRules(ctx context.Context) ([]alerting.Rule, error)
}

type sloSummaryApp struct {
	App       string  `json:"app"`
	Firing    bool    `json:"firing"`
	Page      bool    `json:"page"`
	MaxBurn   float64 `json:"max_burn"`
	Objective string  `json:"objective"`
	Target    float64 `json:"target"`
}

type sloSummaryResponse struct {
	Rules   int `json:"rules"`
	Apps    int `json:"apps"`
	Firing  int `json:"firing"`
	Paging  int `json:"paging"`
	Healthy int `json:"healthy"`
	// Worst lists the highest burning apps, firing first.
	Worst       []sloSummaryApp `json:"worst"`
	GeneratedAt string          `json:"generated_at"`
}

// summarizeSLO folds stored slo_burn rule state into counts. It reads the state
// the alert evaluator last wrote, so it costs no telemetry query.
func summarizeSLO(rules []alerting.Rule, now time.Time) sloSummaryResponse {
	out := sloSummaryResponse{Worst: []sloSummaryApp{}, GeneratedAt: now.UTC().Format(time.RFC3339)}
	apps := map[string]bool{}
	var rows []sloSummaryApp
	for _, r := range rules {
		if r.Kind != alerting.KindSLOBurn || r.SLO == nil || !r.Enabled {
			continue
		}
		out.Rules++
		app := strings.TrimPrefix(r.ResourceID, "service:")
		row := sloSummaryApp{App: app, Firing: r.Firing, Page: r.Firing && r.Severity == alerting.SeverityCritical,
			Objective: r.SLO.Objective, Target: r.SLO.Target}
		if r.LastValue != nil {
			row.MaxBurn = *r.LastValue
		}
		apps[app] = true
		switch {
		case row.Page:
			out.Paging++
			out.Firing++
		case row.Firing:
			out.Firing++
		default:
			out.Healthy++
		}
		rows = append(rows, row)
	}
	out.Apps = len(apps)
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Firing != rows[j].Firing {
			return rows[i].Firing
		}
		return rows[i].MaxBurn > rows[j].MaxBurn
	})
	if len(rows) > sloSummaryTopApps {
		rows = rows[:sloSummaryTopApps]
	}
	out.Worst = append(out.Worst, rows...)
	return out
}

// handleSLOSummary handles GET /api/v1/slo/summary: fleet counts of slo_burn
// rules by firing state and the worst burning apps.
func (rt *Router) handleSLOSummary(w http.ResponseWriter, r *http.Request) {
	lister, ok := rt.alertRules.(sloRuleLister)
	if !ok {
		writeError(w, http.StatusNotImplemented, "alert rules are not configured on this control plane")
		return
	}
	key, err := rt.summaryScopeKey(r, "slo")
	if err != nil {
		rt.internalError(w, "api: slo summary: resolve caller failed", err)
		return
	}
	v, err := rt.cachedSummary(r.Context(), key, func(ctx context.Context) (any, error) {
		rules, err := lister.ListRules(ctx)
		if err != nil {
			return nil, err
		}
		return summarizeSLO(rules, time.Now()), nil
	})
	if err != nil {
		rt.internalError(w, "api: slo summary failed", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
