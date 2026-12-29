package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Planners for release, routing and credential changes. GET requests only.

func canaryFor(ctx context.Context, c *apiclient.Client, name string) (apiclient.CanaryResource, error) {
	// ref: 25be2f05ca81
	if name == "" {
		return apiclient.CanaryResource{}, errors.New("name is required")
	}
	cur, err := c.GetCanary(ctx, name)
	if err != nil {
		return apiclient.CanaryResource{}, fmt.Errorf("get canary of %q: %w", name, err)
	}
	return cur, nil
}

func planStartCanary(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in canaryStartInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	cur, err := canaryFor(ctx, c, in.Name)
	if err != nil {
		return PlanResult{}, err
	}
	share := fmt.Sprintf("%d%% of traffic", in.Weight)
	if len(in.Stages) > 0 {
		share = fmt.Sprintf("stages %v", in.Stages)
	}
	res := PlanResult{
		Summary: fmt.Sprintf("run %s beside %s with %s", emptyAs(in.Image, planUnknown), in.Name, share),
		Changes: []PlanChange{{Field: "canary", Before: "none", After: emptyAs(in.Image, planUnknown)}},
		Note:    "The current release keeps the rest of the traffic.",
	}
	if cur.Active {
		res.Changes[0].Before = cur.Image
		res.Blockers = []string{"a canary is already running: promote or abort it first"}
	}
	return res, nil
}

func planPromoteCanary(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in appNameInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	cur, err := canaryFor(ctx, c, in.Name)
	if err != nil {
		return PlanResult{}, err
	}
	if !cur.Active {
		return PlanResult{Summary: in.Name + " has no canary", Blockers: []string{"there is no canary to promote"}}, nil
	}
	app, err := c.GetApp(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get app %q: %w", in.Name, err)
	}
	return PlanResult{
		Summary: fmt.Sprintf("deploy the canary image to all of %s, skipping remaining stages", in.Name),
		Changes: []PlanChange{{Field: "image", Before: app.Image, After: cur.Image}, {Field: "canary.weight", Before: fmt.Sprintf("%d%%", cur.Weight), After: "removed"}},
	}, nil
}

func planAbortCanary(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in appNameInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	cur, err := canaryFor(ctx, c, in.Name)
	if err != nil {
		return PlanResult{}, err
	}
	if !cur.Active {
		return PlanResult{Summary: "no change: " + in.Name + " has no canary"}, nil
	}
	return PlanResult{
		Summary: fmt.Sprintf("remove the canary of %s: all traffic returns to the current release", in.Name),
		Changes: []PlanChange{{Field: "canary", Before: fmt.Sprintf("%s at %d%%", cur.Image, cur.Weight), After: "none"}},
	}, nil
}

func planRevokeModelKey(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in modelKeyInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.Name == "" || in.KeyID == "" {
		return PlanResult{}, errors.New("name and key_id are required")
	}
	keys, err := c.ListModelKeys(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("list keys of model %q: %w", in.Name, err)
	}
	i := slices.IndexFunc(keys, func(k apiclient.ModelKeyResource) bool { return k.ID == in.KeyID })
	if i < 0 {
		return PlanResult{Summary: "no such key", Blockers: []string{"model " + in.Name + " has no key with that id"}}, nil
	}
	k := keys[i]
	return PlanResult{
		Summary: fmt.Sprintf("revoke key %s (%s) of model %s: %d requests are in flight, it cannot be undone", k.Name, k.KeyPrefix, in.Name, k.InFlight),
		Changes: []PlanChange{{Field: "key." + k.ID, Before: k.Status, After: "revoked"}},
	}, nil
}

func planRunScheduledTask(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in runScheduledTaskInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.Name == "" || in.ID == "" {
		return PlanResult{}, errors.New("name and id are required")
	}
	task, err := c.GetScheduledTask(ctx, in.Name, in.ID)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get scheduled task %q of %q: %w", in.ID, in.Name, err)
	}
	return PlanResult{
		Summary: fmt.Sprintf("run %q in %s now", strings.Join(task.Command, " "), in.Name),
		Note:    "What the command changes is unknown. Last run: " + emptyAs(task.LastRunStatus, "never") + ".",
	}, nil
}

func planDeleteWellKnown(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in wellKnownDeleteInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.Name == "" || in.Domain == "" || in.File == "" {
		return PlanResult{}, errors.New("name, domain and file are required")
	}
	cur, err := c.GetDomainWellKnown(ctx, in.Name, in.Domain)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get well known files of %q: %w", in.Domain, err)
	}
	i := slices.IndexFunc(cur.Files, func(f apiclient.DomainWellKnownFile) bool { return f.Kind == in.File })
	if i < 0 {
		return PlanResult{Summary: fmt.Sprintf("no change: %s does not serve %s", in.Domain, in.File)}, nil
	}
	return PlanResult{
		Summary: fmt.Sprintf("stop serving %s on %s", in.File, in.Domain),
		Changes: []PlanChange{{Field: "well_known." + in.File, Before: cur.Files[i].URL, After: "removed"}},
	}, nil
}
