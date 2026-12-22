package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// rollbackArchRefusal says why a server of app cannot run the release image, "" when it can or
// nothing is known. local marks an image that only exists as a local build.
func (rt *Router) rollbackArchRefusal(ctx context.Context, app, ref, buildTag string, local bool) string {
	// ref: fe3aa62fc4c5
	if archChecksOff() || rt.apps == nil {
		return ""
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		rt.logger.Warn("api: rollback: cpu type check skipped", slog.String("name", app), slog.String("error", err.Error()))
		return ""
	}
	archs := rt.releaseArchs(ctx, app, ref, buildTag, local)
	for _, id := range append([]string{svc.NodeID}, svc.ReplicaNodes...) {
		have := rt.placedArch(ctx, id)
		if placement.RunsOn(have, archs) {
			continue
		}
		want := strings.Join(archs, " or ")
		return fmt.Sprintf("this release is built for %s and server %q runs %s: move the app to a %s server, or redeploy from source so it is built for %s",
			want, rt.serverName(ctx, id), have, want, have)
	}
	return ""
}

// releaseArchs asks the registry for pushed images, since a local copy shows only one platform of them.
func (rt *Router) releaseArchs(ctx context.Context, app, ref, buildTag string, local bool) []string {
	if !local {
		if archs := rt.registryImageArchs(ctx, ref); len(archs) > 0 {
			return archs
		}
	} else if insp, ok := rt.dockerPinger.(docker.ImageDetailInspector); ok {
		if d, err := insp.InspectImageDetails(ctx, ref); err == nil && d != nil && d.Arch != "" {
			return []string{placement.NormalizeArch(d.Arch)}
		}
	}
	return rt.builtArchs(ctx, app, buildTag)
}

// builtArchs is the CPU type the recorded build of tag targeted.
func (rt *Router) builtArchs(ctx context.Context, app, tag string) []string {
	if rt.buildPerf == nil || tag == "" {
		return nil
	}
	runs, err := rt.buildPerf.ListBuildRuns(ctx, app, buildRunsForSize)
	if err != nil {
		rt.logger.Warn("api: rollback: list builds failed", slog.String("name", app), slog.String("error", err.Error()))
		return nil
	}
	for _, r := range runs {
		if r.Tag != tag {
			continue
		}
		var out []string
		for _, p := range strings.Split(r.Platform, ",") {
			if a := archOf(strings.TrimSpace(p)); a != "" {
				out = append(out, a)
			}
		}
		return out
	}
	return nil
}

// serverName is what an operator calls the server id, the control plane included.
func (rt *Router) serverName(ctx context.Context, id string) string {
	if id == "" || id == controlHostID {
		id = rt.localNodeID
	}
	if rt.nodes != nil && id != "" {
		if n, err := rt.nodes.GetNode(ctx, id); err == nil && n != nil && n.Name != "" {
			return n.Name
		}
	}
	if id == "" || id == rt.localNodeID {
		return "the control plane server"
	}
	return id
}

// rollbackRefArch is rollbackArchRefusal for a recorded deploy attempt.
func (rt *Router) rollbackRefArch(ctx context.Context, target store.DeployAttempt, pin *store.RollbackPin, ref string) string {
	local := target.DigestReason == store.DigestReasonLocalBuild || (pin != nil && pin.PinRef == ref)
	return rt.rollbackArchRefusal(ctx, target.ServiceName, ref, target.Image, local)
}

// rollbackNamedArch is rollbackArchRefusal for a rollback that names only an image.
func (rt *Router) rollbackNamedArch(ctx context.Context, app, image string) string {
	local := false
	if rt.deployAttempts != nil {
		attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
		if err != nil {
			rt.logger.Warn("api: rollback: list deploys failed", slog.String("name", app), slog.String("error", err.Error()))
		}
		for _, a := range attempts {
			if unpinnedRef(a.Image) == unpinnedRef(image) {
				local = a.DigestReason == store.DigestReasonLocalBuild
				break
			}
		}
	}
	return rt.rollbackArchRefusal(ctx, app, image, unpinnedRef(image), local)
}
