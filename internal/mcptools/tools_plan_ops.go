package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/glincker/levelrail/internal/apiclient"
)

// The planners here cover rollback to a deploy, sleep, load balancer and model delete, from reads only.
func init() {
	// ref: a9d4950c4445
	planners["rollback_app_to_deploy"] = planRollbackToDeploy
	planners["set_app_sleep"] = planSetAppSleep
	planners["set_app_load_balancer"] = planSetLoadBalancer
	planners["clear_app_load_balancer"] = planClearLoadBalancer
	planners["delete_model"] = planDeleteModel
}

func planRollbackToDeploy(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in rollbackToDeployInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	app, err := c.GetApp(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get app %q: %w", in.Name, err)
	}
	d, err := c.GetDeploy(ctx, in.Name, in.DeployID)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get deploy %q of %q: %w", in.DeployID, in.Name, err)
	}
	res := PlanResult{
		Summary: fmt.Sprintf("roll %s back to deploy %s", in.Name, d.ID),
		Changes: []PlanChange{{Field: "image", Before: app.Image, After: d.Image}},
	}
	if d.Status != "succeeded" {
		res.Blockers = append(res.Blockers, fmt.Sprintf("deploy %s is %s, only a succeeded attempt can be rolled back to", d.ID, d.Status))
	}
	if !in.OverrideFreeze {
		if freeze, ferr := c.GetDeployFreeze(ctx, in.Name); ferr != nil {
			res.Blockers = append(res.Blockers, freezeUnknownBlocker)
		} else if freeze.Status.Frozen {
			res.Blockers = append(res.Blockers, "a deploy freeze window is active (override_freeze needs a reason)")
		}
	}
	return res, nil
}

func planSetAppSleep(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in setAppSleepInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	cur, err := c.GetAppSleep(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get sleep state for app %q: %w", in.Name, err)
	}
	res := PlanResult{Summary: fmt.Sprintf("sleep %s for %s", in.Action, in.Name)}
	state := func(on, asleep bool) string {
		switch {
		case asleep:
			return "asleep"
		case on:
			return "enabled"
		}
		return "disabled"
	}
	before := state(cur.Enabled, cur.Sleeping)
	switch in.Action {
	case "enable":
		res.Changes = []PlanChange{{Field: "sleep", Before: before, After: "enabled"}}
	case "disable":
		res.Changes = []PlanChange{{Field: "sleep", Before: before, After: "disabled"}}
	case "now":
		res.Changes = []PlanChange{{Field: "sleep", Before: before, After: "asleep"}}
		res.Note = "The app stops answering until the next request wakes it."
	case "wake":
		res.Changes = []PlanChange{{Field: "sleep", Before: before, After: "running"}}
	default:
		return PlanResult{}, fmt.Errorf("unknown sleep action %q", in.Action)
	}
	return res, nil
}

func planSetLoadBalancer(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in setLoadBalancerInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	cur, err := c.GetLoadBalancer(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get load balancer for app %q: %w", in.Name, err)
	}
	res := PlanResult{Summary: fmt.Sprintf("replace the load balancer config of %s", in.Name)}
	switch {
	case !cur.Configured || cur.Config == nil:
		res.Changes = []PlanChange{{Field: "load_balancer", Before: "none (one upstream)", After: emptyAs(in.Config.Algorithm, "round_robin")}}
	case reflect.DeepEqual(*cur.Config, in.Config):
		res.Summary = fmt.Sprintf("no change: the load balancer of %s already matches", in.Name)
	default:
		res.Changes = []PlanChange{{Field: "load_balancer.algorithm", Before: emptyAs(cur.Config.Algorithm, "round_robin"), After: emptyAs(in.Config.Algorithm, "round_robin")}}
		res.Note = "Other settings are replaced as a whole; applied on the next reconcile pass."
	}
	return res, nil
}

func planClearLoadBalancer(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in appNameInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	cur, err := c.GetLoadBalancer(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get load balancer for app %q: %w", in.Name, err)
	}
	if !cur.Configured || cur.Config == nil {
		return PlanResult{Summary: fmt.Sprintf("no change: %s has no load balancer", in.Name)}, nil
	}
	return PlanResult{
		Summary: fmt.Sprintf("remove the load balancer of %s", in.Name),
		Changes: []PlanChange{{Field: "load_balancer", Before: emptyAs(cur.Config.Algorithm, "round_robin"), After: "none (one upstream)"}},
	}, nil
}

func planDeleteModel(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in modelNameInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	m, err := c.GetModel(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get model %q: %w", in.Name, err)
	}
	return PlanResult{
		Summary: fmt.Sprintf("delete model %s", in.Name),
		Changes: []PlanChange{{Field: "model." + in.Name, Before: "deployed " + m.Model + " on " + m.Engine, After: "deleted"}},
		Note:    "The container is removed; the weights volume is kept.",
	}, nil
}
