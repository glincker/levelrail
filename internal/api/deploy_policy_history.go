package api

import (
	"context"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envPolicyHistoryMaxDays     = "APP_POLICY_HISTORY_MAX_DAYS"
	defaultPolicyHistoryMaxDays = 90
)

// historyRules are the rules a past deploy can still be judged by: a deploy record keeps its image, not its settings.
var historyRules = []string{policy.RuleAllowedRegistries, policy.RuleForbidLatestTag, policy.RuleRequireDigest}

type policyHistoryApp struct {
	App     string   `json:"app"`
	Flagged int      `json:"flagged"`
	Codes   []string `json:"codes"`
}

type policyHistory struct {
	Days    int                `json:"days"`
	Deploys int                `json:"deploys"`
	Flagged int                `json:"flagged"`
	Apps    []policyHistoryApp `json:"apps"`
}

func policyHistoryMaxDays() int {
	// ref: fbbb9d95f8d3
	if n, err := strconv.Atoi(os.Getenv(envPolicyHistoryMaxDays)); err == nil && n > 0 {
		return n
	}
	return defaultPolicyHistoryMaxDays
}

func imageRulesOn(set policy.Set) policy.Set {
	out := policy.Set{}
	for _, id := range historyRules {
		if r, ok := set[id]; ok && r.Mode != "" && r.Mode != policy.ModeOff {
			out[id] = r
		}
	}
	return out
}

// add judges one app's successful deploys since cutoff by their image.
func (h *policyHistory) add(app string, set policy.Set, attempts []store.DeployAttempt, cutoff time.Time) {
	row := policyHistoryApp{App: app, Codes: []string{}}
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusSucceeded || a.Source == store.DeployAttemptSourceStop || a.Image == "" || a.StartedAt.Before(cutoff) {
			continue
		}
		h.Deploys++
		vs := policy.Evaluate(set, policy.Subject{Image: a.Image})
		if len(vs) == 0 {
			continue
		}
		row.Flagged++
		for _, v := range vs {
			if !slices.Contains(row.Codes, v.Code) {
				row.Codes = append(row.Codes, v.Code)
			}
		}
	}
	if row.Flagged > 0 {
		h.Flagged += row.Flagged
		h.Apps = append(h.Apps, row)
	}
}

type deployAttemptLightLister interface {
	ListDeployAttemptsLightByService(ctx context.Context, names []string) (map[string][]store.DeployAttempt, error)
}

// policyHistoryFor is nil when no past deploy can be judged by the rules in force.
func (rt *Router) policyHistoryFor(ctx context.Context, sets map[string]policy.Set, days int, now time.Time) (*policyHistory, error) {
	if rt.deployAttempts == nil || len(sets) == 0 {
		return nil, nil
	}
	h := &policyHistory{Days: min(days, policyHistoryMaxDays()), Apps: []policyHistoryApp{}}
	cutoff := now.AddDate(0, 0, -h.Days)
	names := make([]string, 0, len(sets))
	for name := range sets {
		names = append(names, name)
	}
	slices.Sort(names)
	var batch map[string][]store.DeployAttempt
	lister, batched := rt.deployAttempts.(deployAttemptLightLister)
	if batched {
		var err error
		if batch, err = lister.ListDeployAttemptsLightByService(ctx, names); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		attempts := batch[name]
		if !batched {
			var err error
			if attempts, err = rt.deployAttempts.ListDeployAttempts(ctx, name); err != nil {
				return nil, err
			}
		}
		h.add(name, sets[name], attempts, cutoff)
	}
	return h, nil
}
