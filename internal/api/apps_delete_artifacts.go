package api

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// rollbackPinDeleter is the optional pin-row cleanup on the deploy gate store.
type rollbackPinDeleter interface {
	DeleteRollbackPin(ctx context.Context, serviceName, attemptID string) error
}

// removeAppArtifactsUnlessReused runs the by-name cleanup under the name lock and skips it when a
// same-name app was recreated during teardown, so it cannot delete the replacement's uploads or cache.
func (rt *Router) removeAppArtifactsUnlessReused(ctx context.Context, name, nodeID string) {
	unlock := lockAppName(name)
	defer unlock()
	if _, err := rt.apps.GetDesiredService(ctx, name); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.logger.Warn("api: delete app: could not confirm the name is gone, artifact cleanup skipped", slog.String("error", err.Error()), slog.String("name", name))
		return
	} else if err == nil {
		rt.logger.Info("api: delete app: name reused during teardown, artifact cleanup skipped", slog.String("name", name))
		return
	}
	rt.removeAppArtifacts(ctx, name, nodeID)
}

// removeAppArtifacts drops what a deleted app leaves on the host: build cache,
// upload archives and, unless an undo can still bring the app back, its images.
func (rt *Router) removeAppArtifacts(ctx context.Context, name, nodeID string) {
	rt.clearDeletedAppBuildCache(ctx, name)
	rt.dropAppEnvContract(ctx, name)
	rt.dropAppCacheEpoch(ctx, name)
	rt.removeAppPushMirror(name)
	rt.removeNextImageCacheVolume(ctx, name, nodeID)
	if st := rt.uploadStore(); st != nil {
		if err := st.RemoveApp(name); err != nil {
			rt.logger.Warn("api: delete app: remove uploads failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	// An undo needs the built images: they go when the entry is purged or expires.
	if _, soft := ctx.Value(softDeleteKey{}).(func(context.Context) error); !soft {
		rt.removeAppImageArtifacts(ctx, name, nodeID)
	}
}

// removeExpiredAppImages removes the images a soft delete kept, once its undo entry is gone.
// The caller holds the app name lock.
func (rt *Router) removeExpiredAppImages(ctx context.Context, e store.RecentlyDeleted) {
	snap, err := readAppUndo(e.Snapshot)
	if err != nil || !rt.appGone(ctx, e.Name) {
		rt.logger.Warn("api: purge: images kept, app state unknown or name in use", slog.String("name", e.Name))
		return
	}
	rt.removeAppImageArtifacts(ctx, e.Name, snap.NodeID)
}

// removeAppImageArtifacts drops the rollback pin tags and locally built images of name. Unused only
// (Docker refuses to remove an image a container still runs); failures are logged.
func (rt *Router) removeAppImageArtifacts(ctx context.Context, name, nodeID string) {
	var pins []store.RollbackPin
	if rt.deployGate != nil {
		var err error
		if pins, err = rt.deployGate.ListRollbackPins(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: list rollback pins failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.imageGuard != nil {
		// Holders go first, or Docker keeps the images they reference.
		if err := rt.imageGuard.DropApp(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove image holders failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.imageInventory != nil {
		rt.removeAppImages(ctx, name, nodeID, pins)
	}
	if del, ok := rt.deployGate.(rollbackPinDeleter); ok {
		for _, p := range pins {
			if err := del.DeleteRollbackPin(ctx, name, p.DeployAttemptID); err != nil {
				rt.logger.Warn("api: delete app: remove rollback pin failed", slog.String("error", err.Error()), slog.String("name", name))
			}
		}
	}
}

func (rt *Router) removeAppImages(ctx context.Context, name, nodeID string, pins []store.RollbackPin) {
	// The resolver knows the control plane's own node only as "", not by its node id.
	if rt.isLocalNode(nodeID) {
		nodeID = ""
	}
	inv, err := rt.imageInventory(nodeID)
	if err != nil {
		rt.logger.Warn("api: delete app: image inventory unavailable", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	// A suspended clone has no container, so only its desired state shows that it still needs the image.
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: delete app: list apps failed, images kept", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	var used []string
	for _, s := range services {
		used = append(used, taggedImageRef(s.Image), s.ImageID)
	}
	refs := map[string]bool{}
	for _, p := range pins {
		refs[p.PinRef] = true
	}
	keep := map[string]bool{}
	for _, ref := range used {
		keep[ref] = true
	}
	if recs, lerr := inv.ListAllImages(ctx); lerr == nil {
		for _, r := range recs {
			for _, tag := range tagsInUse(r, used) {
				keep[tag] = true
			}
			if r.Containers > 0 {
				continue
			}
			for _, tag := range r.Tags {
				if imageRepoIs(tag, name) {
					refs[tag] = true
				}
			}
		}
	}
	for ref := range refs {
		if keep[ref] {
			continue
		}
		if err := inv.RemoveImage(ctx, ref); err != nil {
			rt.logger.Warn("api: delete app: remove image failed", slog.String("error", err.Error()), slog.String("ref", ref))
		}
	}
}

// tagsInUse returns the tags of r that must stay: the used ones, or all of them when r is
// used by id or digest only, since dropping its last tag would delete the content.
func tagsInUse(r docker.ImageRecord, used []string) []string {
	var tags []string
	for _, t := range r.Tags {
		if slices.Contains(used, t) {
			tags = append(tags, t)
		}
	}
	if len(tags) == 0 && r.MatchesRef(used) {
		return r.Tags
	}
	return tags
}

// taggedImageRef spells out the implied latest tag, the way the daemon lists it.
func taggedImageRef(ref string) string {
	if ref == "" || strings.Contains(ref, "@") || strings.LastIndex(ref, ":") > strings.LastIndex(ref, "/") {
		return ref
	}
	return ref + ":latest"
}

// imageRepoIs matches a locally built image (repository equals the app name)
// without touching registry images that merely end in that name.
func imageRepoIs(tag, name string) bool {
	repo := tag
	if i := strings.LastIndex(tag, ":"); i > strings.LastIndex(tag, "/") {
		repo = tag[:i]
	}
	return repo == name
}

// dropAppCacheEpoch ends the app instance's cache token so a same-name app starts cold.
// Failure is logged and never blocks the delete.
func (rt *Router) dropAppCacheEpoch(ctx context.Context, name string) {
	d, ok := any(rt.apps).(interface {
		DeleteAppCacheEpoch(ctx context.Context, name string) error
	})
	if !ok {
		return
	}
	if err := d.DeleteAppCacheEpoch(ctx, name); err != nil {
		rt.logger.Warn("api: delete app: end cache instance failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}

// clearDeletedAppBuildCache drops the app's BuildKit cache mounts, which
// otherwise outlive it and cannot be cleared by name. Best effort.
func (rt *Router) clearDeletedAppBuildCache(ctx context.Context, name string) {
	if rt.appBuildCache == nil {
		return
	}
	id := build.AppCacheKey(ctx, name)
	if id == "" {
		return
	}
	res, err := rt.appBuildCache.PruneAppCache(ctx, id, rt.siblingCacheIDs(ctx, id))
	if err != nil {
		rt.logger.Warn("api: delete app: clear build cache failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	appCacheUsageMemo.drop(id)
	rt.logger.Info("api: delete app: build cache cleared", slog.String("name", name), slog.Int64("freed_bytes", res.FreedBytes))
}

// removeNextImageCacheVolume drops the app's Next.js image cache volume. It is a pure
// cache, so no delete_data confirmation applies; only the control plane's own node is reachable.
func (rt *Router) removeNextImageCacheVolume(ctx context.Context, name, nodeID string) {
	if rt.orphanedVolumes == nil || !rt.isLocalNode(nodeID) {
		return
	}
	vol := deploy.NextImageCacheVolume(name)
	listed, err := rt.orphanedVolumes.ListNamedVolumes(ctx)
	if err != nil {
		rt.logger.Debug("api: delete app: list volumes failed", slog.String("error", err.Error()), slog.String("volume", vol))
		return
	}
	found := false
	for _, v := range listed {
		if v.Name == vol {
			found = true
			break
		}
	}
	if !found {
		return
	}
	if err := rt.orphanedVolumes.RemoveVolume(ctx, vol); err != nil {
		rt.logger.Debug("api: delete app: next image cache volume not removed", slog.String("error", err.Error()), slog.String("volume", vol))
	}
}
