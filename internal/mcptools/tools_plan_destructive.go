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

// The planners here use GET requests only, with the caller's own token. What
// cannot be read is reported as unknown, never as nothing.

const planUnknown = "unknown"

func planStopDatabase(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	// ref: cf4c6fd91208
	var in databaseNameInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.Name == "" {
		return PlanResult{}, errors.New("name is required")
	}
	db, err := c.GetDatabase(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get database %q: %w", in.Name, err)
	}
	if db.Suspended {
		return PlanResult{Summary: fmt.Sprintf("no change: database %s is already stopped", in.Name)}, nil
	}
	apps := planUnknown
	if links, lerr := c.ListDatabaseLinks(ctx, in.Name); lerr == nil {
		names := make([]string, 0, len(links))
		for _, l := range links {
			names = append(names, l.App)
		}
		slices.Sort(names)
		apps = emptyAs(strings.Join(slices.Compact(names), ", "), "none linked")
	}
	return PlanResult{
		Summary: fmt.Sprintf("stop database %s (%s %s): its container is removed, data is kept. Linked apps that lose it: %s", in.Name, db.Engine, db.Version, apps),
		Changes: []PlanChange{{Field: "database." + in.Name, Before: "not stopped", After: "stopped"}},
		Note:    "Apps that connect without a link are not listed.",
	}, nil
}

func planDrainNode(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in drainNodeInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.ID == "" {
		return PlanResult{}, errors.New("id is required")
	}
	plan, err := c.GetNodeDrainPlan(ctx, in.ID, in.TargetNodeID)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get drain plan of node %q: %w", in.ID, err)
	}
	res := PlanResult{Summary: fmt.Sprintf("drain node %s: %d workloads move (stopped there, started elsewhere), %d stay", in.ID, plan.Moves, plan.Stays),
		Note: "Downtime per workload is unknown from this plan; call preview_move for one workload."}
	for _, it := range plan.Items {
		after := "stays: " + emptyAs(it.Reason, planUnknown)
		if it.TargetNode != nil {
			after = "moves to " + emptyAs(it.TargetNode.Name, it.TargetNode.ID) + " (" + emptyAs(it.Method, "method "+planUnknown) + ")"
		}
		res.Changes = append(res.Changes, PlanChange{Field: it.Kind + "." + it.Name, Before: "on node " + in.ID, After: after})
	}
	return res, nil
}

// planPruneSystem reports the server's own named plan (GET /system/prune/plan).
func planPruneSystem(ctx context.Context, c *apiclient.Client, _ json.RawMessage) (PlanResult, error) {
	plan, err := c.PlanSystemPrune(ctx)
	if err != nil {
		return PlanResult{}, fmt.Errorf("plan system prune: %w", err)
	}
	detail, err := asDetail(plan)
	if err != nil {
		return PlanResult{}, fmt.Errorf("encode prune plan: %w", err)
	}
	res := PlanResult{
		Summary: fmt.Sprintf("prune removes %d containers, %d images, %d volumes with their data and %d bytes of build cache",
			len(plan.ContainersRemoved), len(plan.ImagesRemoved), len(plan.VolumesRemoved), plan.BuildCacheReclaimedBytes),
		Note:   "Only the control plane's server is read; what prune removes on other servers is unknown.",
		Detail: detail,
	}
	for _, g := range []struct {
		kind  string
		names []string
	}{{"container", plan.ContainersRemoved}, {"image", plan.ImagesRemoved}, {"volume", plan.VolumesRemoved}} {
		for _, name := range g.names {
			res.Changes = append(res.Changes, PlanChange{Field: g.kind + "." + name, Before: "unused", After: "removed"})
		}
	}
	return res, nil
}

func planImageGC(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in imageGCInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	keep := -1
	if in.KeepPerApp != nil {
		keep = *in.KeepPerApp
	}
	inv, err := c.ListImages(ctx, in.Node, keep)
	if err != nil {
		return PlanResult{}, fmt.Errorf("list images: %w", err)
	}
	res := PlanResult{Note: "min_age_hours is not applied here, so this can list more than is removed. preview_image_gc gives the exact list."}
	for _, img := range inv.Images {
		if img.Protected || img.Unmanaged || img.InUse {
			continue
		}
		res.Changes = append(res.Changes, PlanChange{Field: "image." + img.ID,
			Before: fmt.Sprintf("%s, %d bytes", emptyAs(strings.Join(img.Tags, ","), "untagged"), img.SizeBytes), After: "removed"})
	}
	res.Summary = fmt.Sprintf("remove up to %d images", len(res.Changes))
	return res, nil
}

func planBuildCachePrune(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in pruneBuildCacheInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	bc, err := c.GetBuildCache(ctx, in.Node)
	if err != nil {
		return PlanResult{}, fmt.Errorf("get build cache: %w", err)
	}
	if !bc.Supported {
		return PlanResult{Summary: "what would be removed is unknown: " + emptyAs(bc.Reason, "build cache is not readable on this server")}, nil
	}
	return PlanResult{
		Summary: fmt.Sprintf("remove idle build cache, up to %d of %d bytes", bc.ReclaimableBytes, bc.TotalBytes),
		Changes: []PlanChange{{Field: "build_cache", Before: fmt.Sprintf("%d bytes in %d records", bc.TotalBytes, bc.RecordCount), After: "idle records removed"}},
		Note:    "The age limit is not applied here. preview_build_cache_prune lists the exact records.",
	}, nil
}

func planUnbindBucket(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in bindBucketInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.App == "" || in.BucketID == "" {
		return PlanResult{}, errors.New("app and bucket_id are required")
	}
	buckets, err := c.ListStorageBuckets(ctx, in.App)
	if err != nil {
		return PlanResult{}, fmt.Errorf("list storage buckets of app %q: %w", in.App, err)
	}
	i := slices.IndexFunc(buckets, func(b apiclient.StorageBucket) bool {
		return b.ID == in.BucketID && slices.ContainsFunc(b.Apps, func(a apiclient.BucketAppRef) bool { return a.AppName == in.App })
	})
	if i < 0 {
		return PlanResult{Summary: fmt.Sprintf("no change: bucket %s is not bound to %s", in.BucketID, in.App)}, nil
	}
	keys := emptyAs(strings.Join(buckets[i].EnvKeys, ", "), planUnknown)
	return PlanResult{
		Summary: fmt.Sprintf("unbind bucket %s from %s. The bucket and its objects are kept. Env vars removed on the next deploy: %s", buckets[i].Name, in.App, keys),
		Changes: []PlanChange{{Field: "bucket." + buckets[i].Name, Before: "bound to " + in.App, After: "unbound"}},
	}, nil
}

func planTeardownPreview(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in previewActionInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.Name == "" || in.PR <= 0 {
		return PlanResult{}, errors.New("name and a positive pr_number are required")
	}
	previews, err := c.ListPreviewEnvironments(ctx, in.Name)
	if err != nil {
		return PlanResult{}, fmt.Errorf("list previews of app %q: %w", in.Name, err)
	}
	i := slices.IndexFunc(previews, func(p apiclient.PreviewEnvironmentResource) bool { return p.PRNumber == in.PR })
	if i < 0 {
		return PlanResult{Summary: fmt.Sprintf("no change: %s has no preview for pull request %d", in.Name, in.PR)}, nil
	}
	p := previews[i]
	res := PlanResult{
		Summary: fmt.Sprintf("remove the preview of pull request %d of %s: its containers are stopped and removed", in.PR, in.Name),
		Changes: []PlanChange{{Field: "preview", Before: emptyAs(p.State, p.Status), After: "removed"}},
	}
	for _, d := range p.EphemeralDatabases {
		res.Changes = append(res.Changes, PlanChange{Field: "database." + d.DatabaseName, Before: "preview database", After: "removed with its data"})
	}
	for _, d := range p.DatabaseIsolations {
		res.Changes = append(res.Changes, PlanChange{Field: "database_role." + d.RoleName, Before: "preview role on " + d.DatabaseName, After: "removed"})
	}
	if p.DatabasesUnknown {
		res.Note = "Which preview databases are removed is unknown: they could not be read."
	}
	return res, nil
}

func planVolumeRollback(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in volumeRollbackInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.Volume == "" || in.Snapshot == "" {
		return PlanResult{}, errors.New("volume and snapshot are required")
	}
	prev, err := c.PreviewVolumeRollback(ctx, in.Volume, in.Snapshot)
	if err != nil {
		return PlanResult{}, fmt.Errorf("preview rollback of volume %q: %w", in.Volume, err)
	}
	res := PlanResult{
		Summary: fmt.Sprintf("put volume %s back to snapshot %s: data written since is lost. Containers that must stop first: %s",
			in.Volume, in.Snapshot, emptyAs(strings.Join(prev.UsedBy, ", "), "none")),
		Changes: []PlanChange{{Field: "volume." + in.Volume, Before: "current data", After: "data of snapshot " + in.Snapshot}},
	}
	for _, s := range prev.Destroys {
		res.Changes = append(res.Changes, PlanChange{Field: "snapshot." + s, Before: "exists", After: "destroyed"})
	}
	return res, nil
}

func planMoveComposeStack(ctx context.Context, c *apiclient.Client, raw json.RawMessage) (PlanResult, error) {
	var in composeMoveStartInput
	if err := decodeArgs(raw, &in); err != nil {
		return PlanResult{}, err
	}
	if in.Name == "" || in.NodeID == "" {
		return PlanResult{}, errors.New("name and node_id are required")
	}
	prev, err := c.PreviewComposeMove(ctx, in.Name, in.NodeID)
	if err != nil {
		return PlanResult{}, fmt.Errorf("plan move of %q: %w", in.Name, err)
	}
	detail, err := asDetail(prev)
	if err != nil {
		return PlanResult{}, fmt.Errorf("encode move preview: %w", err)
	}
	res := PlanResult{
		Summary: fmt.Sprintf("stop, copy and restart %s on node %s. Services stopped: %s", in.Name, in.NodeID, emptyAs(strings.Join(prev.Order, ", "), planUnknown)),
		Detail:  detail,
	}
	for _, s := range prev.Services {
		res.Changes = append(res.Changes, PlanChange{Field: "service." + s.Resource, Before: "on node " + emptyAs(s.FromNodeID, "local"), After: "on node " + s.ToNodeID})
		if !s.Allowed {
			res.Blockers = append(res.Blockers, s.Resource+": "+emptyAs(s.Refusal, planUnknown))
		}
	}
	if !prev.Allowed && len(res.Blockers) == 0 {
		res.Blockers = []string{"the move is refused, reason " + planUnknown}
	}
	return res, nil
}
