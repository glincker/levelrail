package api

import (
	"net/http"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/deploywhy"
	"github.com/glincker/levelrail/internal/lognorm"
	"github.com/glincker/levelrail/internal/store"
)

// whyEnvHistoryRows bounds the env history read for one verdict.
const whyEnvHistoryRows = 500

// whyEnvBy names who last touched each changed key between the last good deploy and this one.
// Callers without read:sensitive get nothing, the same rule as the env contract check.
func (rt *Router) whyEnvBy(r *http.Request, a, base store.DeployAttempt, c deploywhy.Changes) []deploywhy.EnvBy {
	if rt.envProtect.changes == nil || !rt.callerHasAbility(r, AbilityReadSensitive) {
		return nil
	}
	changed := map[string]bool{}
	for _, group := range [][]string{c.EnvAdded, c.EnvChanged, c.EnvRemoved} {
		for _, k := range group {
			changed[k] = true
		}
	}
	if len(changed) == 0 {
		return nil
	}
	rows, err := rt.envProtect.changes.ListEnvChanges(r.Context(), a.ServiceName, whyEnvHistoryRows, 0)
	if err != nil {
		return nil
	}
	latest := map[string]deploywhy.EnvBy{}
	for _, row := range rows {
		if !changed[row.Key] || row.At.Before(base.StartedAt) || row.At.After(a.StartedAt) {
			continue
		}
		if _, seen := latest[row.Key]; seen {
			continue
		}
		latest[row.Key] = deploywhy.EnvBy{Key: row.Key, Action: row.Action, Actor: lognorm.Scrub(row.Actor), Source: row.Source, At: row.At.UTC().Format(time.RFC3339)}
	}
	out := make([]deploywhy.EnvBy, 0, len(latest))
	for _, e := range latest {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// whyEnvHints lists the env contract rules the app's current env breaks, so a failed
// deploy names the key and the rule. Key names need read:sensitive.
func (rt *Router) whyEnvHints(r *http.Request, a store.DeployAttempt) []deploywhy.EnvHint {
	if !rt.callerHasAbility(r, AbilityReadSensitive) {
		return nil
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), a.ServiceName)
	if err != nil {
		return nil
	}
	v, err := rt.envContractViolations(r.Context(), svc, nil)
	if err != nil {
		return nil
	}
	limit := failureOptions().MaxLines
	out := make([]deploywhy.EnvHint, 0, len(v))
	for _, x := range v {
		if limit > 0 && len(out) >= limit {
			break
		}
		out = append(out, deploywhy.EnvHint{Key: x.Key, Kind: string(x.Kind), Reason: lognorm.Scrub(x.Reason)})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
