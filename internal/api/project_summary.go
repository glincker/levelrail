package api

import (
	"net/http"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// defaultProjectSummaryStackMax caps stack kinds per project card; the
// env var lets an operator widen it without a rebuild.
const defaultProjectSummaryStackMax = 3

func projectSummaryStackMax() int {
	// ref: 6869399e852d
	if v, err := strconv.Atoi(os.Getenv("LEVELRAIL_PROJECT_SUMMARY_STACK_MAX")); err == nil && v > 0 {
		return v
	}
	return defaultProjectSummaryStackMax
}

// projectSummary is the literal facts a project card shows, built only from
// resources the caller can read so it never names anything hidden.
type projectSummary struct {
	Environments []string `json:"environments,omitempty"`
	LastDeployAt string   `json:"last_deploy_at,omitempty"`
	Stack        []string `json:"stack,omitempty"`
}

// buildProjectSummaries groups already stored rows by project. Rows the
// caller cannot read are skipped before any name, time or kind is read.
func buildProjectSummaries(services []store.DesiredService, databases []store.DesiredDatabase, canApp, canDB func(string) bool, envNames map[string]string, lastDeploy map[string]time.Time, stackMax int) map[string]projectSummary {
	envSet := map[string]map[string]bool{}
	latest := map[string]time.Time{}
	kinds := map[string]map[string]int{}
	bump := func(project, kind string) {
		if kinds[project] == nil {
			kinds[project] = map[string]int{}
		}
		kinds[project][kind]++
	}
	for _, s := range services {
		if s.ProjectID == "" || !canApp(s.Name) {
			continue
		}
		if name := envNames[s.EnvironmentID]; name != "" {
			if envSet[s.ProjectID] == nil {
				envSet[s.ProjectID] = map[string]bool{}
			}
			envSet[s.ProjectID][name] = true
		}
		if t, ok := lastDeploy[s.Name]; ok && t.After(latest[s.ProjectID]) {
			latest[s.ProjectID] = t
		}
		kind, _ := classifyApp(kindInputFor(s, false))
		bump(s.ProjectID, kind)
	}
	for _, d := range databases {
		if d.ProjectID == "" || !canDB(d.Name) {
			continue
		}
		bump(d.ProjectID, d.Engine)
	}

	out := map[string]projectSummary{}
	for id := range mergeKeys(envSet, latest, kinds) {
		sum := projectSummary{}
		for n := range envSet[id] {
			sum.Environments = append(sum.Environments, n)
		}
		sort.Strings(sum.Environments)
		if t := latest[id]; !t.IsZero() {
			sum.LastDeployAt = t.UTC().Format(time.RFC3339)
		}
		sum.Stack = topKinds(kinds[id], stackMax)
		out[id] = sum
	}
	return out
}

func mergeKeys(envSet map[string]map[string]bool, latest map[string]time.Time, kinds map[string]map[string]int) map[string]bool {
	keys := map[string]bool{}
	for k := range envSet {
		keys[k] = true
	}
	for k := range latest {
		keys[k] = true
	}
	for k := range kinds {
		keys[k] = true
	}
	return keys
}

// topKinds orders by count then name so the card is stable between reads.
func topKinds(counts map[string]int, limit int) []string {
	names := make([]string, 0, len(counts))
	for k := range counts {
		if k != "" {
			names = append(names, k)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > limit {
		names = names[:limit]
	}
	return names
}

// attachProjectSummaries fills Summary on a list page in a fixed number of
// queries, whatever the project count.
func (rt *Router) attachProjectSummaries(r *http.Request, out []projectResource) {
	ctx := r.Context()
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return
	}
	canApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return
	}
	envNames := rt.environmentNames(ctx, services)
	var lastDeploy map[string]time.Time
	if src, ok := rt.deployAttempts.(latestDeployActivitySource); ok {
		lastDeploy, _ = src.LatestDeployActivity(ctx)
	}
	sums := buildProjectSummaries(services, databases, canApp, canDB, envNames, lastDeploy, projectSummaryStackMax())
	for i := range out {
		if s, ok := sums[out[i].ID]; ok {
			s := s
			out[i].Summary = &s
		}
	}
}
