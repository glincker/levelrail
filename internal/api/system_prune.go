package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/store"
)

// systemPruneResponse is POST /api/v1/system/prune's wire shape: exactly
// what got removed and how much space came back, per resource kind, plus
// any per-stage error that didn't stop the rest (docker.PruneResult's own
// doc comment). Mirrors drainNodeResponse's own "report what happened,
// don't just say done" shape (internal/api/nodes.go) for the same reason:
// this is a fleet-wide, no-undo action, so an operator needs to see
// exactly what it did.
type systemPruneResponse struct {
	ContainersRemoved        []string `json:"containers_removed"`
	ContainersReclaimedBytes uint64   `json:"containers_reclaimed_bytes"`
	ImagesRemoved            []string `json:"images_removed"`
	ImagesReclaimedBytes     uint64   `json:"images_reclaimed_bytes"`
	VolumesRemoved           []string `json:"volumes_removed"`
	VolumesReclaimedBytes    uint64   `json:"volumes_reclaimed_bytes"`
	BuildCacheReclaimedBytes uint64   `json:"build_cache_reclaimed_bytes"`
	Errors                   []string `json:"errors,omitempty"`
}

// handleSystemPrune handles POST /api/v1/system/prune: a manual "clean
// up now" action (the same one-click-action shape RestartAppButton's own
// POST /apps/{name}/restart already establishes on the frontend), gated
// at AbilityRoot (router.go's own route registration) because unlike a
// single app's restart, this touches every stopped container, dangling
// image, and anonymous volume on the whole daemon, not one app's own
// resources.
//
// 501 when no DockerPruner is configured (this control plane started
// without a working Docker connection), the same "not configured" shape
// every other optional-dependency route in this package already uses
// (see Builder's own 501 branch on handleTriggerBuild). 500 only if this
// handler's own desired-state lookup fails before Prune is even called;
// once Prune runs, every stage's own failure is reported inside the 200
// response body (Errors), never surfaced as a 5xx, matching
// handleDrainNode's own "partial failure is still a real, reportable
// outcome" shape.
func (rt *Router) handleSystemPrune(w http.ResponseWriter, r *http.Request) {
	if rt.dockerPruner == nil {
		writeError(w, http.StatusNotImplemented, "docker pruning is not configured on this control plane")
		return
	}

	if why := rt.orphanReaper.AskNow(r.Context()).Held; why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	keep, err := rt.pruneKeepNames(r.Context())
	if err != nil {
		rt.internalError(w, "api: system prune: compute desired container names failed", err)
		return
	}

	result, err := rt.pruneDocker(r.Context(), keep)
	if err != nil {
		rt.internalError(w, "api: system prune: read what to keep failed", err)
		return
	}
	if len(result.Errors) > 0 {
		rt.logger.Error("api: system prune: one or more stages failed",
			slog.Any("errors", result.Errors),
			slog.Int("containers_removed", len(result.ContainersRemoved)),
			slog.Int("images_removed", len(result.ImagesRemoved)),
			slog.Int("volumes_removed", len(result.VolumesRemoved)),
		)
	}

	writeJSON(w, http.StatusOK, systemPruneResponseFor(result))
}

// handleSystemPrunePlan handles GET /api/v1/system/prune/plan: the response of
// POST /system/prune listing what it would remove, with nothing removed.
func (rt *Router) handleSystemPrunePlan(w http.ResponseWriter, r *http.Request) {
	planner, ok := rt.dockerPruner.(prunePlanner)
	if !ok {
		writeError(w, http.StatusNotImplemented, "docker pruning cannot be previewed on this control plane")
		return
	}
	if why := rt.orphanReaper.AskNow(r.Context()).Held; why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	keep, err := rt.pruneKeepNames(r.Context())
	if err != nil {
		rt.internalError(w, "api: system prune plan: compute desired container names failed", err)
		return
	}
	spare, err := rt.pruneSpare(r.Context(), keep)
	if err != nil {
		rt.internalError(w, "api: system prune plan: read what to keep failed", err)
		return
	}
	plan, err := planner.PlanPrune(r.Context(), spare)
	if err != nil {
		rt.internalError(w, "api: system prune plan failed", err)
		return
	}
	writeJSON(w, http.StatusOK, systemPruneResponseFor(plan))
}

type prunePlanner interface {
	PlanPrune(ctx context.Context, keep docker.PruneKeep) (docker.PruneResult, error)
}

var _ prunePlanner = (*docker.Client)(nil)

func systemPruneResponseFor(result docker.PruneResult) systemPruneResponse {
	return systemPruneResponse{
		ContainersRemoved:        orEmpty(result.ContainersRemoved),
		ContainersReclaimedBytes: result.ContainersReclaimedBytes,
		ImagesRemoved:            orEmpty(result.ImagesRemoved),
		ImagesReclaimedBytes:     result.ImagesReclaimedBytes,
		VolumesRemoved:           orEmpty(result.VolumesRemoved),
		VolumesReclaimedBytes:    result.VolumesReclaimedBytes,
		BuildCacheReclaimedBytes: result.BuildCacheReclaimedBytes,
		Errors:                   result.Errors,
	}
}

// pruneSpare is what the manual prune and its plan leave alone besides desired containers.
func (rt *Router) pruneSpare(ctx context.Context, keep []string) (docker.PruneKeep, error) {
	var policy janitor.Policy
	if rt.janitorStore != nil {
		var err error
		if policy, err = janitor.LoadPolicy(ctx, rt.janitorStore); err != nil {
			return docker.PruneKeep{}, err
		}
	}
	protected, err := rt.stoppedAppImages(ctx)
	if err != nil {
		return docker.PruneKeep{}, err
	}
	return docker.PruneKeep{
		Containers: keep, Images: protected, ImageKept: policy.KeepsImage, VolumeKept: policy.KeepsVolume,
	}, nil
}

// stoppedAppImages is the image and content ID of every stopped app, sleeping ones included.
func (rt *Router) stoppedAppImages(ctx context.Context) ([]string, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list desired services: %w", err)
	}
	var out []string
	for _, svc := range services {
		if svc.Suspended {
			// The content ID too: a tag moved since the deploy leaves the sleeping image dangling.
			out = append(out, svc.Image)
			if id := svc.LocalImageID(); id != "" {
				out = append(out, id)
			}
		}
	}
	return out, nil
}

// pruneDocker runs the manual prune, sparing stopped apps' images and what the cleanup policy keeps.
// Nothing is removed when the policy cannot be read or this pruner cannot follow it.
func (rt *Router) pruneDocker(ctx context.Context, keep []string) (docker.PruneResult, error) {
	var policy janitor.Policy
	if rt.janitorStore != nil {
		var err error
		if policy, err = janitor.LoadPolicy(ctx, rt.janitorStore); err != nil {
			return docker.PruneResult{}, err
		}
	}
	p, ok := rt.dockerPruner.(interface {
		PruneKeeping(ctx context.Context, keep docker.PruneKeep) docker.PruneResult
	})
	if !ok {
		if len(policy.KeepImages) > 0 || len(policy.KeepVolumes) > 0 {
			return docker.PruneResult{}, errors.New("this runtime cannot follow the cleanup keep lists")
		}
		return rt.dockerPruner.Prune(ctx, keep), nil
	}
	spare, err := rt.pruneSpare(ctx, keep)
	if err != nil {
		return docker.PruneResult{}, err
	}
	return p.PruneKeeping(ctx, spare), nil
}

// orEmpty turns a nil slice into an empty one so the JSON wire shape is
// always "[]", never "null", the same convention handleListImages
// already follows for its own []imageResource return.
func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// releasedContainerStore names the containers a deploy stopped and may have to start again.
type releasedContainerStore interface {
	ReleasedContainerNames(ctx context.Context) ([]string, error)
}

// pruneKeepNames is what no prune may remove: every desired container, every one a deploy stopped and may
// start again, and every one somebody kept after a restore.
func (rt *Router) pruneKeepNames(ctx context.Context) ([]string, error) {
	names, err := rt.desiredContainerNames(ctx)
	if err != nil {
		return nil, err
	}
	if rs, ok := rt.apps.(releasedContainerStore); ok {
		released, err := rs.ReleasedContainerNames(ctx)
		if err != nil {
			return nil, err
		}
		names = append(names, released...)
	}
	return append(names, rt.orphanReaper.Ask().Kept(orphans.KindContainer)...), nil
}

// desiredContainerNames returns every container name the reconciler
// currently considers desired: every replica of every application
// service, plus one per database. This is docker.Client.PruneContainers'
// keep list (internal/docker/prune.go), so a stopped-but-desired
// container (application.Controller's ensureReplicaRunning restarts a
// crashed container in place by ID rather than always recreating one)
// is never treated as garbage by POST /system/prune.
//
// The database container name formula ("db-" + name) is duplicated here
// from internal/reconcile/database's own unexported containerName
// rather than imported: that package's reconciler-core convergence
// logic is deliberately out of scope to modify for this feature (unlike
// internal/reconcile/application.ContainerName, which was already
// exported for exactly this cross-package "derive the same name"
// purpose before this feature existed, see internal/reconcile/ingress's
// own use of it). If internal/reconcile/database's naming ever changes,
// this must change with it; there is no compiler-enforced link between
// the two, only this comment.
func (rt *Router) desiredContainerNames(ctx context.Context) ([]string, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list desired services: %w", err)
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list desired databases: %w", err)
	}

	names := make([]string, 0, len(services)+len(databases))
	for _, svc := range services {
		names = append(names, desiredServiceContainerNames(svc)...)
	}
	for _, db := range databases {
		names = append(names, "db-"+db.Name)
	}
	return names, nil
}

// desiredServiceContainerNames is every replica target name svc's
// current desired state could produce, mirroring
// internal/reconcile/application's own replicaContainerName (unexported
// there, reproduced here rather than exported purely for this one extra
// caller: it is a one-line formula built directly on top of the already-
// exported application.ContainerName, not independent logic that could
// drift the way a second hashing scheme would).
func desiredServiceContainerNames(svc store.DesiredService) []string {
	return orphans.DesiredServiceContainerNames(svc)
}
