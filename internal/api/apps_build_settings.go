package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionAppBuildSettingsChange is the audit event for a build settings save.
const AuditActionAppBuildSettingsChange = "app.build_settings.change"

// BuildSettingsStore is the store surface the build settings routes need. *store.DB satisfies it.
type BuildSettingsStore interface {
	GetAppBuildSettings(ctx context.Context, appName string) (store.AppBuildSettings, bool, error)
	SaveAppBuildSettings(ctx context.Context, s store.AppBuildSettings) error
}

// appBuildSettingsResource is the wire shape. Builder and Dockerfile path
// live on the git source; the rest is app_build_settings.
type appBuildSettingsResource struct {
	Builder        string `json:"builder"`
	DockerfilePath string `json:"dockerfile_path"`
	// BaseDirectory is where an empty DockerfilePath looks for the Dockerfile.
	BaseDirectory string   `json:"base_directory,omitempty"`
	Target        string   `json:"target"`
	NoCache       bool     `json:"no_cache"`
	Provider      string   `json:"provider"`
	HasGitSource  bool     `json:"has_git_source"`
	Providers     []string `json:"providers"`
	MaxValueBytes int      `json:"max_value_bytes"`
	UpdatedAt     string   `json:"updated_at,omitempty"`
	// DockerfileOverride replaces the repo Dockerfile at build time; its hash is on the build log.
	DockerfileOverride string       `json:"dockerfile_override"`
	Patches            []buildPatch `json:"patches"`
	OverrideMaxBytes   int          `json:"override_max_bytes"`
	PatchMaxCount      int          `json:"patch_max_count"`
	PatchMaxBytes      int          `json:"patch_max_bytes"`
	// Platforms builds one image for every listed CPU type; empty builds for the app's own server.
	Platforms       []string `json:"platforms"`
	PlatformChoices []string `json:"platform_choices"`
	// PlatformsBlocked says why such a build cannot run now: registry_off, transfer_off, registry_key or registry_starting.
	PlatformsBlocked string `json:"platforms_blocked,omitempty"`
}

// buildPatch is one named unified diff on the wire.
type buildPatch struct {
	Name string `json:"name"`
	Diff string `json:"diff"`
}

// setAppBuildSettingsRequest uses pointers so an omitted field keeps its value.
type setAppBuildSettingsRequest struct {
	Builder        *string `json:"builder,omitempty"`
	DockerfilePath *string `json:"dockerfile_path,omitempty"`
	Target         *string `json:"target,omitempty"`
	NoCache        *bool   `json:"no_cache,omitempty"`
	Provider       *string `json:"provider,omitempty"`
	// DockerfileOverride "" clears it; Patches replaces the whole ordered list.
	DockerfileOverride *string       `json:"dockerfile_override,omitempty"`
	Patches            *[]buildPatch `json:"patches,omitempty"`
	// Platforms [] goes back to one CPU type.
	Platforms *[]string `json:"platforms,omitempty"`
}

func buildSettingValueMax() int {
	// id: 49d21b71347f
	return runtimesettings.ClampLimit(runtimesettings.KeyBuildSettingValueMaxBytes, 0)
}

func (rt *Router) loadAppBuildSettings(ctx context.Context, name string) (appBuildSettingsResource, error) {
	out := appBuildSettingsResource{
		Providers: build.RailpackProviders(), MaxValueBytes: buildSettingValueMax(), Patches: []buildPatch{},
		OverrideMaxBytes: runtimesettings.ClampLimit(runtimesettings.KeyBuildOverrideMaxBytes, 0),
		PatchMaxCount:    runtimesettings.ClampLimit(runtimesettings.KeyBuildPatchMaxCount, 0),
		PatchMaxBytes:    runtimesettings.ClampLimit(runtimesettings.KeyBuildPatchMaxBytes, 0),
		Platforms:        []string{}, PlatformChoices: build.MultiPlatforms(),
	}
	blocked, err := rt.platformsBlocked(ctx)
	if err != nil {
		return out, err
	}
	out.PlatformsBlocked = blocked
	if rt.gitSources != nil {
		gs, err := rt.gitSources.GetGitSource(ctx, name)
		if err != nil && !errors.Is(err, store.ErrGitSourceNotFound) {
			return out, err
		}
		if err == nil && gs != nil {
			out.HasGitSource, out.Builder, out.DockerfilePath = true, gs.BuildType, gs.BuildPath
			out.BaseDirectory = gs.BaseDirectory
		}
	}
	if rt.buildSettings != nil {
		s, _, err := rt.buildSettings.GetAppBuildSettings(ctx, name)
		if err != nil {
			return out, err
		}
		out.Target, out.NoCache, out.Provider, out.UpdatedAt = s.Target, s.NoCache, s.Provider, s.UpdatedAt
		out.DockerfileOverride = s.DockerfileOverride
		out.Platforms = append(out.Platforms, s.Platforms...)
		for _, p := range s.Patches {
			out.Patches = append(out.Patches, buildPatch{Name: p.Name, Diff: p.Diff})
		}
	}
	return out, nil
}

// requireApp writes the uniform 404 and reports whether the app exists.
func (rt *Router) requireBuildSettingsApp(w http.ResponseWriter, r *http.Request, name string) bool {
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return false
	} else if err != nil {
		rt.internalError(w, "api: build settings: load app failed", err, slog.String("name", name))
		return false
	}
	return true
}

// handleGetAppBuildSettings handles GET /api/v1/apps/{name}/build-settings.
func (rt *Router) handleGetAppBuildSettings(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.requireBuildSettingsApp(w, r, name) {
		return
	}
	out, err := rt.loadAppBuildSettings(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get build settings failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetAppBuildSettings handles PUT /api/v1/apps/{name}/build-settings.
// It only stores settings; the next build uses them, no deploy starts here.
// Concurrent saves are last writer wins, like PUT git-source/build.
func (rt *Router) handleSetAppBuildSettings(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := withRequestOrigin(r.Context(), r)
	req, ok := decodeJSON[setAppBuildSettingsRequest](w, r, 16<<10)
	if !ok {
		return
	}
	if rt.buildSettings == nil {
		writeError(w, http.StatusNotImplemented, "build settings are not configured on this control plane")
		return
	}
	if !rt.requireBuildSettingsApp(w, r, name) {
		return
	}
	// Builder and Dockerfile path are git source fields, gated like PUT git-source/build.
	sourceFields := req.Builder != nil || req.DockerfilePath != nil || req.DockerfileOverride != nil || req.Patches != nil
	if sourceFields && !rt.callerHasAbility(r, AbilityWriteSensitive) {
		writeError(w, http.StatusForbidden, "changing the builder, Dockerfile path, Dockerfile override or patches needs the write:sensitive ability")
		return
	}
	maxLen := buildSettingValueMax()
	for _, v := range []*string{req.Builder, req.DockerfilePath, req.Target, req.Provider} {
		if v != nil && len(*v) > maxLen {
			writeError(w, http.StatusBadRequest, "a build setting value is too long")
			return
		}
	}
	cur, err := rt.loadAppBuildSettings(ctx, name)
	if err != nil {
		rt.internalError(w, "api: set build settings: load failed", err, slog.String("name", name))
		return
	}
	next, sourceChanged, settingsChanged := mergeBuildSettings(cur, req)
	if err := validateBuildPatches(next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := build.ValidateSettings(build.Settings{Target: next.Target, NoCache: next.NoCache, Provider: next.Provider}, maxLen); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := build.ValidatePlatforms(next.Platforms); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(next.Platforms) > 0 && slices.Contains(settingsChanged, "platforms") && cur.PlatformsBlocked != "" {
		writeError(w, http.StatusConflict, platformsBlockedMessage(cur.PlatformsBlocked))
		return
	}
	if (len(settingsChanged) > 0 || len(sourceChanged) > 0) && rt.deploysFromServicesMap(ctx, name) {
		writeError(w, http.StatusConflict, "this app deploys from a services map, which does not apply stored build settings; set them in that map instead")
		return
	}
	if (len(settingsChanged) > 0 || len(sourceChanged) > 0) && rt.refuseBindMountApps(w, r, name) {
		return
	}
	if len(sourceChanged) > 0 {
		if !rt.saveBuildSettingsSource(ctx, w, name, next) {
			return
		}
		rt.auditAppBuildSettings(r, name, sourceChanged)
	}
	if len(settingsChanged) > 0 {
		row := store.AppBuildSettings{AppName: name, Target: next.Target, NoCache: next.NoCache, Provider: next.Provider, DockerfileOverride: next.DockerfileOverride, Platforms: next.Platforms}
		for _, p := range next.Patches {
			row.Patches = append(row.Patches, store.BuildPatch{Name: p.Name, Diff: p.Diff})
		}
		if err := rt.buildSettings.SaveAppBuildSettings(ctx, row); errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		} else if err != nil {
			rt.internalError(w, "api: set build settings failed", err, slog.String("name", name))
			return
		}
		rt.auditAppBuildSettings(r, name, settingsChanged)
	}
	out, err := rt.loadAppBuildSettings(ctx, name)
	if err != nil {
		rt.internalError(w, "api: set build settings: reload failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// mergeBuildSettings applies the present request fields and names the changed
// keys, split by where they are stored.
func mergeBuildSettings(cur appBuildSettingsResource, req setAppBuildSettingsRequest) (next appBuildSettingsResource, source, settings []string) {
	next = cur
	pick := func(key string, in *string, dst *string, changed *[]string) {
		if in != nil && strings.TrimSpace(*in) != *dst {
			*dst = strings.TrimSpace(*in)
			*changed = append(*changed, key)
		}
	}
	pick("builder", req.Builder, &next.Builder, &source)
	pick("dockerfile_path", req.DockerfilePath, &next.DockerfilePath, &source)
	pick("target", req.Target, &next.Target, &settings)
	pick("provider", req.Provider, &next.Provider, &settings)
	if req.DockerfileOverride != nil && *req.DockerfileOverride != next.DockerfileOverride {
		next.DockerfileOverride = *req.DockerfileOverride
		settings = append(settings, "dockerfile_override")
	}
	if req.Patches != nil {
		if build.TextSHA256(patchListKey(*req.Patches)) != build.TextSHA256(patchListKey(next.Patches)) {
			settings = append(settings, "patches")
		}
		next.Patches = *req.Patches
	}
	if req.NoCache != nil && *req.NoCache != next.NoCache {
		next.NoCache = *req.NoCache
		settings = append(settings, "no_cache")
	}
	if req.Platforms != nil {
		if picked := slices.Sorted(slices.Values(*req.Platforms)); !slices.Equal(picked, next.Platforms) {
			next.Platforms = picked
			settings = append(settings, "platforms")
		}
	}
	return next, source, settings
}

func (rt *Router) deploysFromServicesMap(ctx context.Context, name string) bool {
	if rt.gitSources == nil {
		return false
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	return err == nil && gs != nil && len(gs.Services) > 0
}

// saveBuildSettingsSource writes builder and Dockerfile path through the git
// source, with the same checks PUT git-source/build applies.
func (rt *Router) saveBuildSettingsSource(ctx context.Context, w http.ResponseWriter, name string, next appBuildSettingsResource) bool {
	if rt.gitSources == nil || !next.HasGitSource {
		writeError(w, http.StatusConflict, "connect a git source before setting the builder or Dockerfile path")
		return false
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		rt.internalError(w, "api: set build settings: load git source failed", err, slog.String("name", name))
		return false
	}
	buildType, err := normalizeGitSourceBuildType(next.Builder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	base, p, err := validateGitSourceBuildPaths(buildType, gs.BaseDirectory, next.DockerfilePath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	if err := validateGitSourceStaticBuild(name, buildType, p, gs.BuildCommand, gs.PublishDir); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	if err := rt.gitSources.SetGitSourceBuild(ctx, name, buildType, p, base, gs.BuildCommand, gs.PublishDir); err != nil {
		rt.internalError(w, "api: set build settings: save git source failed", err, slog.String("name", name))
		return false
	}
	if buildType != spec.BuildStatic && gs.StaticSPA {
		if err := rt.gitSources.SetGitSourceStaticSPA(ctx, name, false); err != nil {
			rt.internalError(w, "api: set build settings: clear spa failed", err, slog.String("name", name))
			return false
		}
	}
	return true
}

// auditAppBuildSettings records which keys changed, never their values.
func (rt *Router) auditAppBuildSettings(r *http.Request, app string, changed []string) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: build settings audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, _ := json.Marshal(map[string]any{"app": app, "changed": changed})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWrite, Method: http.MethodPut, Path: "/api/v1/apps/" + app + "/build-settings", StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionAppBuildSettingsChange,
		Detail:     string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: build settings audit save failed", slog.String("error", err.Error()), slog.String("app", app))
	}
}

type heldBuildSettingsKey struct{}

// withHeldBuildSettings makes a replay build with the settings snapshotted at hold time.
func withHeldBuildSettings(ctx context.Context, s *deploy.HeldBuildSettings) context.Context {
	if s == nil {
		return ctx
	}
	return context.WithValue(ctx, heldBuildSettingsKey{}, *s)
}

// snapshotBuildSettings is what a protected hold stores; never nil, so a
// replay never falls back to settings changed after the hold.
func (rt *Router) snapshotBuildSettings(ctx context.Context, name string) *deploy.HeldBuildSettings {
	snap := &deploy.HeldBuildSettings{}
	if rt.buildSettings == nil {
		return snap
	}
	if s, found, err := rt.buildSettings.GetAppBuildSettings(ctx, name); err == nil && found {
		snap.Target, snap.NoCache, snap.Provider = s.Target, s.NoCache, s.Provider
		snap.DockerfileOverride, snap.Platforms = s.DockerfileOverride, s.Platforms
		for _, p := range s.Patches {
			snap.Patches = append(snap.Patches, deploy.HeldPatch{Name: p.Name, Diff: p.Diff})
		}
	}
	return snap
}

// applyAppBuildSettings layers the stored (or held) settings onto a deploy request.
// A load failure keeps the request as is so a build never stalls on it.
func (rt *Router) applyAppBuildSettings(ctx context.Context, name string, req *deploy.Request) {
	if fresh, _ := ctx.Value(forceFreshKey{}).(bool); fresh {
		req.NoCache, req.PullBase = true, true
	}
	if held, ok := ctx.Value(heldBuildSettingsKey{}).(deploy.HeldBuildSettings); ok {
		hs := store.AppBuildSettings{Target: held.Target, NoCache: held.NoCache, Provider: held.Provider, DockerfileOverride: held.DockerfileOverride, Platforms: held.Platforms}
		for _, p := range held.Patches {
			hs.Patches = append(hs.Patches, store.BuildPatch{Name: p.Name, Diff: p.Diff})
		}
		applyStoredBuildSettings(hs, req)
		return
	}
	if rt.buildSettings == nil {
		return
	}
	s, found, err := rt.buildSettings.GetAppBuildSettings(ctx, name)
	if err != nil {
		rt.logger.Warn("api: load build settings failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	if found {
		applyStoredBuildSettings(s, req)
	}
}

func applyStoredBuildSettings(s store.AppBuildSettings, req *deploy.Request) {
	if req.Target == "" {
		req.Target = s.Target
	}
	req.NoCache = req.NoCache || s.NoCache
	if req.RailpackProvider == "" {
		req.RailpackProvider = s.Provider
	}
	req.DockerfileOverride, req.Platforms = s.DockerfileOverride, s.Platforms
	for _, p := range s.Patches {
		req.SourcePatches = append(req.SourcePatches, build.SourcePatch{Name: p.Name, Diff: p.Diff})
	}
}

func patchListKey(ps []buildPatch) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Name + "\x00" + p.Diff + "\x00")
	}
	return b.String()
}

// validateBuildPatches enforces the runtime caps and unique, plain patch names.
func validateBuildPatches(s appBuildSettingsResource) error {
	if len(s.DockerfileOverride) > s.OverrideMaxBytes {
		return fmt.Errorf("the Dockerfile override is %d bytes, the limit is %d (%s)", len(s.DockerfileOverride), s.OverrideMaxBytes, runtimesettings.KeyBuildOverrideMaxBytes)
	}
	if len(s.Patches) > s.PatchMaxCount {
		return fmt.Errorf("%d patches, the limit is %d (%s)", len(s.Patches), s.PatchMaxCount, runtimesettings.KeyBuildPatchMaxCount)
	}
	seen := map[string]bool{}
	for _, p := range s.Patches {
		switch {
		case p.Name == "" || len(p.Name) > 100 || strings.ContainsAny(p.Name, "\x00\r\n"):
			return fmt.Errorf("patch name %q must be 1 to 100 characters on one line", p.Name)
		case seen[p.Name]:
			return fmt.Errorf("patch name %q is used twice", p.Name)
		case strings.TrimSpace(p.Diff) == "":
			return fmt.Errorf("patch %q is empty", p.Name)
		case len(p.Diff) > s.PatchMaxBytes:
			return fmt.Errorf("patch %q is %d bytes, the limit is %d (%s)", p.Name, len(p.Diff), s.PatchMaxBytes, runtimesettings.KeyBuildPatchMaxBytes)
		}
		seen[p.Name] = true
	}
	return nil
}
