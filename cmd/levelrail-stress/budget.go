package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// budgetProbe is one read measured on its own (no concurrent load) against a
// key in scripts/perf-budget.txt.
type budgetProbe struct {
	Label string
	Key   string
	Path  func(app string) string
}

var budgetProbes = []budgetProbe{
	{"BUDGET apps list", "cp_apps_list_p95_ms", func(string) string { return "/api/v1/apps" }},
	{"BUDGET app overview", "cp_app_overview_p95_ms", func(a string) string { return "/api/v1/apps/" + a }},
	{"BUDGET deploy history", "cp_deploy_history_p95_ms", func(a string) string { return "/api/v1/apps/" + a + "/deploys" }},
	{"BUDGET system status", "cp_system_status_p95_ms", func(string) string { return "/api/v1/system/status" }},
}

// parseBudgets reads "key value" lines, skipping blanks and # comments.
func parseBudgets(data string) (map[string]float64, error) {
	// ref: 0cdd9d005f68
	out := map[string]float64{}
	sc := bufio.NewScanner(strings.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			return nil, fmt.Errorf("budget line %d: want \"key value\"", n)
		}
		v, err := strconv.ParseFloat(f[1], 64)
		if err != nil {
			return nil, fmt.Errorf("budget line %d: %w", n, err)
		}
		out[f[0]] = v
	}
	return out, sc.Err()
}

func loadBudgets(path string) (map[string]float64, error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied flag path
	if err != nil {
		return nil, err
	}
	return parseBudgets(string(data))
}

// runBudgetProbes samples each probe sequentially, cycling through the seeded apps.
func runBudgetProbes(ctx context.Context, rec *recorder, c *http.Client, api string, apps []string, samples int) {
	if len(apps) == 0 {
		return
	}
	for _, p := range budgetProbes {
		for i := 0; i < samples && ctx.Err() == nil; i++ {
			rec.do(ctx, c, p.Label, http.MethodGet, api+p.Path(apps[i%len(apps)]), nil)
		}
	}
}

// judgeBudgets adds one check per probe that has a budget line.
func judgeBudgets(r *Report, budgets map[string]float64) {
	for _, p := range budgetProbes {
		limit, ok := budgets[p.Key]
		if !ok {
			continue
		}
		for _, e := range r.Endpoints {
			if e.Endpoint == p.Label {
				r.Checks = append(r.Checks, Check{Name: p.Label + " p95 ms", Limit: limit, Actual: e.P95Ms, Pass: e.P95Ms <= limit})
				r.Pass = r.Pass && e.P95Ms <= limit
			}
		}
	}
}
