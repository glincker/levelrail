package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/usagecost"
)

// CostMonthlyApp is one app or database's cost inside a project for the month.
type CostMonthlyApp struct {
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	Compute float64 `json:"compute"`
	Storage float64 `json:"storage"`
	Egress  float64 `json:"egress"`
	Idle    float64 `json:"idle_share"`
	Total   float64 `json:"total"`
}

// CostMonthlyProject is one project's cost for the month with its resources.
type CostMonthlyProject struct {
	ProjectID string           `json:"project_id"`
	Project   string           `json:"project"`
	Total     float64          `json:"total"`
	Apps      []CostMonthlyApp `json:"apps"`
}

// CostMonthlyResponse is GET /api/v1/costs/monthly.
type CostMonthlyResponse struct {
	Month    string               `json:"month"`
	Currency string               `json:"currency"`
	Total    float64              `json:"total"`
	Projects []CostMonthlyProject `json:"projects"`
}

// parseCostMonth reads YYYY-MM, defaulting to the last full month.
func parseCostMonth(v string, now time.Time) (usagecost.Period, string, error) {
	// ref: 6f784f7fde80
	start := usagecost.StartOfMonth(now)
	m := start.AddDate(0, -1, 0)
	if v != "" {
		t, err := time.Parse("2006-01", v)
		if err != nil || t.After(start) {
			return usagecost.Period{}, "", fmt.Errorf("month must be a YYYY-MM month up to the current one")
		}
		m = t.UTC()
	}
	return usagecost.Period{From: m, To: m.AddDate(0, 1, 0)}, m.Format("2006-01"), nil
}

// buildCostMonthly groups the resource rows of a report per project.
func buildCostMonthly(month, currency string, res []usagecost.Group, names map[string]string) CostMonthlyResponse {
	byProject := map[string]*CostMonthlyProject{}
	out := CostMonthlyResponse{Month: month, Currency: currency, Projects: []CostMonthlyProject{}}
	for _, g := range res {
		if g.Kind != usagecost.KindApp && g.Kind != usagecost.KindDatabase {
			continue
		}
		id := g.ProjectID
		p, ok := byProject[id]
		if !ok {
			name := names["project:"+id]
			if id == "" {
				name = "unassigned"
			}
			p = &CostMonthlyProject{ProjectID: id, Project: name, Apps: []CostMonthlyApp{}}
			byProject[id] = p
		}
		p.Apps = append(p.Apps, CostMonthlyApp{Kind: g.Kind, Name: g.Name, Compute: g.Compute, Storage: g.Storage, Egress: g.Egress, Idle: g.Idle, Total: g.Total})
		p.Total += g.Total
		out.Total += g.Total
	}
	for _, p := range byProject {
		sort.Slice(p.Apps, func(i, j int) bool { return p.Apps[i].Total > p.Apps[j].Total })
		out.Projects = append(out.Projects, *p)
	}
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].Total > out.Projects[j].Total })
	return out
}

func writeCostMonthlyCSV(w http.ResponseWriter, rep CostMonthlyResponse) error {
	cw := csv.NewWriter(w)
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }
	if err := cw.Write([]string{"month", "project", "resource_kind", "resource", "compute", "storage", "egress", "idle_share", "total", "currency"}); err != nil {
		return err
	}
	for _, p := range rep.Projects {
		for _, a := range p.Apps {
			rec := []string{rep.Month, usagecost.CSVSafe(p.Project), a.Kind, usagecost.CSVSafe(a.Name), f(a.Compute), f(a.Storage), f(a.Egress), f(a.Idle), f(a.Total), rep.Currency}
			if err := cw.Write(rec); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

// handleCostMonthly returns the cost per project and app for one calendar month, as JSON or CSV.
func (rt *Router) handleCostMonthly(w http.ResponseWriter, r *http.Request) {
	st := rt.usageStore()
	if st == nil {
		writeError(w, http.StatusNotImplemented, usageNotConfigured)
		return
	}
	ctx := r.Context()
	now := time.Now()
	period, month, err := parseCostMonth(r.URL.Query().Get("month"), now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rt.usageEnsureFresh(ctx, now)
	inv, err := rt.usageInventory(ctx)
	if err != nil {
		rt.internalError(w, "api: monthly costs: inventory", err)
		return
	}
	keep, seesIdle, err := rt.usageRowFilter(r, inv)
	if err != nil {
		rt.internalError(w, "api: monthly costs: visibility", err)
		return
	}
	settings, err := st.GetUsageCostSettings(ctx)
	if err != nil {
		rt.internalError(w, "api: monthly costs: settings", err)
		return
	}
	rows, err := rt.usageRows(ctx, st, period.From, period.To, now)
	if err != nil {
		rt.internalError(w, "api: monthly costs: rows", err)
		return
	}
	rep := usagecost.Rollup(period, usagecost.PreviousPeriod(period, false), filterUsageRows(rows, keep), nil, seesIdle)
	out := buildCostMonthly(month, settings.Currency, rep.Resources, rt.usageScopeNames(ctx))
	if r.URL.Query().Get("format") == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="costs-%s.csv"`, month))
		if err := writeCostMonthlyCSV(w, out); err != nil {
			rt.logger.Warn("api: monthly costs: write csv: " + err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, out)
}
