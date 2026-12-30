package preflight

import (
	"time"

	"github.com/glincker/levelrail/internal/policy"
)

// checkPolicy turns guardrail violations into checks: enforce fails, warn
// warns. A clean subject adds no check, so apps without rules see no noise.
func checkPolicy(req Request, env Env) []Check {
	if len(env.Policy) == 0 {
		return nil
	}
	subj := policy.Subject{
		Image: req.Image, MemoryBytes: req.MemoryBytes, NanoCPUs: req.NanoCPUs,
		HasReadiness: req.HasReadiness, Privileged: req.Privileged, HostMounts: req.BindMounts,
		Labels: req.Labels, Replicas: req.Replicas,
		ReadOnlyRootfs: req.ReadOnlyRootfs, EgressMode: req.EgressMode,
	}
	var out []Check
	open, _ := policy.ApplyExceptions(policy.Evaluate(env.Policy, subj), env.PolicyExceptions, time.Now())
	for _, v := range open {
		st := StatusWarn
		// Preflight has no drill history, so the deploy gate is what refuses for rehearsal.
		if v.Blocks() && v.Rule != policy.RuleRequireRehearsal {
			st = StatusFail
		}
		out = append(out, Check{ID: "policy." + v.Rule, Name: "Deploy policy", Status: st, Reason: v.Message, Fix: v.NextAction, Code: v.Code})
	}
	return out
}
