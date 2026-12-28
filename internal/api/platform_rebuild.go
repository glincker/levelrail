package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	goruntime "runtime"
	"slices"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type platformFixResource struct {
	App        string   `json:"app"`
	Source     bool     `json:"has_git_source"`
	NodeArch   string   `json:"node_arch,omitempty"`
	Platforms  []string `json:"platforms"`
	CanRebuild bool     `json:"can_rebuild"`
	Reason     string   `json:"reason,omitempty"`
	Applied    bool     `json:"applied"`
}

const (
	platformFixPrebuilt = "This app runs a prebuilt image, so its publisher must supply an image for this server's CPU. Pick a multi-arch tag if one exists."
	platformFixUnknown  = "The CPU type of the app's server is unknown."
)

// decidePlatformFix is the pure rule: only source builds can be rebuilt for a CPU type.
func decidePlatformFix(source bool, arch, blocked string) (bool, string) {
	// ref: 477dc5d5ad21
	switch {
	case !source:
		return false, platformFixPrebuilt
	case arch == "":
		return false, platformFixUnknown
	case blocked != "":
		return false, platformsBlockedMessage(blocked)
	}
	return true, ""
}

func (rt *Router) nodeArchOf(ctx context.Context, nodeID string) string {
	if rt.isLocalNode(nodeID) {
		return goruntime.GOARCH
	}
	if rt.execRuntime == nil {
		return ""
	}
	runtime, err := rt.execRuntime(nodeID)
	if err != nil {
		return ""
	}
	if insp, ok := runtime.(docker.ImageDetailInspector); ok {
		if p, err := insp.NodePlatform(ctx); err == nil {
			return p.Arch
		}
	}
	return ""
}

func (rt *Router) platformFixState(w http.ResponseWriter, r *http.Request) (platformFixResource, appBuildSettingsResource, bool) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return platformFixResource{}, appBuildSettingsResource{}, false
	}
	var cur appBuildSettingsResource
	if err == nil {
		cur, err = rt.loadAppBuildSettings(r.Context(), name)
	}
	if err != nil {
		rt.internalError(w, "api: platform fix: load failed", err, slog.String("name", name))
		return platformFixResource{}, cur, false
	}
	arch := rt.nodeArchOf(r.Context(), svc.NodeID)
	res := platformFixResource{App: name, Source: cur.HasGitSource, NodeArch: arch, Platforms: append([]string{}, cur.Platforms...)}
	res.CanRebuild, res.Reason = decidePlatformFix(cur.HasGitSource, arch, cur.PlatformsBlocked)
	return res, cur, true
}

// handleGetPlatformFix handles GET /api/v1/apps/{name}/platform-fix.
func (rt *Router) handleGetPlatformFix(w http.ResponseWriter, r *http.Request) {
	if res, _, ok := rt.platformFixState(w, r); ok {
		writeJSON(w, http.StatusOK, res)
	}
}

// handleApplyPlatformFix saves the server's CPU type as the build platform; the caller then deploys through the usual gates.
func (rt *Router) handleApplyPlatformFix(w http.ResponseWriter, r *http.Request) {
	res, cur, ok := rt.platformFixState(w, r)
	if !ok {
		return
	}
	if !res.CanRebuild {
		writeError(w, http.StatusConflict, res.Reason)
		return
	}
	if rt.buildSettings == nil || rt.deploysFromServicesMap(r.Context(), res.App) {
		writeError(w, http.StatusConflict, "this app does not take stored build settings, set the platform in its services map")
		return
	}
	next := []string{res.NodeArch}
	if err := build.ValidatePlatforms(next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !slices.Equal(next, cur.Platforms) {
		row := store.AppBuildSettings{AppName: res.App, Target: cur.Target, NoCache: cur.NoCache, Provider: cur.Provider, DockerfileOverride: cur.DockerfileOverride, Platforms: next}
		for _, p := range cur.Patches {
			row.Patches = append(row.Patches, store.BuildPatch{Name: p.Name, Diff: p.Diff})
		}
		if err := rt.buildSettings.SaveAppBuildSettings(r.Context(), row); err != nil {
			rt.internalError(w, "api: platform fix: save failed", err, slog.String("name", res.App))
			return
		}
		rt.auditAppBuildSettings(r, res.App, []string{"platforms"})
	}
	res.Platforms, res.Applied = next, true
	writeJSON(w, http.StatusOK, res)
}
