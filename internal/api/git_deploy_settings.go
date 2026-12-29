package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/pathfilter"
)

const maxDeployPathGlobs = 50

// deployPathFilter is the path filter a connected source applies to pushes.
func deployPathFilter(gs store.GitSource) pathfilter.Filter {
	return pathfilter.Filter{Paths: gs.DeployPaths, Ignore: gs.DeployPathsIgnore}
}

type gitDeploySettings struct {
	DeployPaths       []string `json:"deploy_paths"`
	DeployPathsIgnore []string `json:"deploy_paths_ignore"`
	ReportStatus      bool     `json:"report_status"`
	WaitForCI         bool     `json:"wait_for_ci"`
	CIRequiredChecks  []string `json:"ci_required_checks"`
	TagPattern        string   `json:"tag_pattern"`
	BranchPattern     string   `json:"branch_pattern"`
	FetchSubmodules   bool     `json:"fetch_submodules"`
	FetchLFS          bool     `json:"fetch_lfs"`
	// TriggerMode is push, release or manual.
	TriggerMode string `json:"trigger_mode"`
	// DependencyFilter skips pushes that touch nothing the app depends on.
	DependencyFilter bool `json:"dependency_filter"`
}

type setGitDeploySettingsRequest struct {
	DeployPaths       *[]string `json:"deploy_paths,omitempty"`
	DeployPathsIgnore *[]string `json:"deploy_paths_ignore,omitempty"`
	ReportStatus      *bool     `json:"report_status,omitempty"`
	WaitForCI         *bool     `json:"wait_for_ci,omitempty"`
	CIRequiredChecks  *[]string `json:"ci_required_checks,omitempty"`
	TagPattern        *string   `json:"tag_pattern,omitempty"`
	BranchPattern     *string   `json:"branch_pattern,omitempty"`
	FetchSubmodules   *bool     `json:"fetch_submodules,omitempty"`
	FetchLFS          *bool     `json:"fetch_lfs,omitempty"`
	TriggerMode       *string   `json:"trigger_mode,omitempty"`
	DependencyFilter  *bool     `json:"dependency_filter,omitempty"`
}

// AuditActionGitFetchExtras marks the audit row of a submodule or LFS toggle.
const AuditActionGitFetchExtras = "git_source.fetch_extras"

// fetchExtrasSetter is the optional store surface for the submodule and LFS toggles.
type fetchExtrasSetter interface {
	SetGitSourceFetchExtras(ctx context.Context, serviceName string, submodules, lfs bool) error
}

// AuditActionGitTriggerPatterns marks the audit row of a trigger pattern change.
const AuditActionGitTriggerPatterns = "git_source.trigger_patterns"

// triggerPatternSetter is the optional store surface for trigger patterns.
type triggerPatternSetter interface {
	SetGitSourceTriggerPatterns(ctx context.Context, serviceName, tagPattern, branchPattern string) error
}

func toGitDeploySettings(gs store.GitSource) gitDeploySettings {
	return gitDeploySettings{
		DeployPaths:       nonNilPaths(gs.DeployPaths),
		DeployPathsIgnore: nonNilPaths(gs.DeployPathsIgnore),
		ReportStatus:      gs.ReportStatus,
		WaitForCI:         gs.WaitForCI,
		CIRequiredChecks:  nonNilPaths(gs.CIRequiredChecks),
		TagPattern:        gs.TagPattern,
		BranchPattern:     gs.BranchPattern,
		FetchSubmodules:   gs.FetchSubmodules,
		FetchLFS:          gs.FetchLFS,
		TriggerMode:       effectiveGitSourceTriggerMode(gs.TriggerMode),
		DependencyFilter:  gs.DependencyFilter,
	}
}

func nonNilPaths(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// handleSetGitDeploySettings updates the push path filters and the status
// reporting flag of an app's connected source. Omitted fields keep their
// current value.
func (rt *Router) handleSetGitDeploySettings(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()

	var req setGitDeploySettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.DeployPaths == nil && req.DeployPathsIgnore == nil && req.ReportStatus == nil && req.WaitForCI == nil && req.CIRequiredChecks == nil && req.TagPattern == nil && req.BranchPattern == nil && req.FetchSubmodules == nil && req.FetchLFS == nil && req.TriggerMode == nil && req.DependencyFilter == nil {
		writeError(w, http.StatusBadRequest, "deploy_paths, deploy_paths_ignore, report_status, wait_for_ci, ci_required_checks, tag_pattern, branch_pattern, fetch_submodules, fetch_lfs, trigger_mode or dependency_filter is required")
		return
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: load git source for deploy settings failed", err, slog.String("name", name))
		return
	}
	next := toGitDeploySettings(*gs)
	if req.DeployPaths != nil {
		next.DeployPaths = *req.DeployPaths
	}
	if req.DeployPathsIgnore != nil {
		next.DeployPathsIgnore = *req.DeployPathsIgnore
	}
	if req.ReportStatus != nil {
		next.ReportStatus = *req.ReportStatus
	}
	if req.WaitForCI != nil {
		next.WaitForCI = *req.WaitForCI
	}
	if req.CIRequiredChecks != nil {
		next.CIRequiredChecks = *req.CIRequiredChecks
	}
	if req.TagPattern != nil {
		next.TagPattern = spec.NormalizeRefPatterns(*req.TagPattern)
	}
	if req.BranchPattern != nil {
		next.BranchPattern = spec.NormalizeRefPatterns(*req.BranchPattern)
	}
	if req.FetchSubmodules != nil {
		next.FetchSubmodules = *req.FetchSubmodules
	}
	if req.FetchLFS != nil {
		next.FetchLFS = *req.FetchLFS
	}
	if req.TriggerMode != nil {
		mode, err := normalizeGitSourceTriggerMode(*req.TriggerMode)
		if err != nil || (gs.ComposePath != "" && mode == spec.TriggerModeManual) {
			writeError(w, http.StatusBadRequest, "trigger_mode must be push, release or manual (a compose source: push or release)")
			return
		}
		next.TriggerMode = mode
	}
	if req.DependencyFilter != nil {
		next.DependencyFilter = *req.DependencyFilter
	}
	if err := rt.validateTriggerPatterns(ctx, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateDeployPaths(next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateCIChecks(next.CIRequiredChecks); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if (req.WaitForCI != nil || req.CIRequiredChecks != nil) && !rt.saveCIGate(w, r, name, next) {
		return
	}
	if (req.TagPattern != nil || req.BranchPattern != nil) && !rt.saveTriggerPatterns(w, r, name, *gs, next) {
		return
	}
	if (req.FetchSubmodules != nil || req.FetchLFS != nil) && !rt.saveFetchExtras(w, r, name, next) {
		return
	}
	if req.TriggerMode != nil && !rt.saveTriggerMode(w, r, name, *gs, next.TriggerMode) {
		return
	}
	if req.DependencyFilter != nil && !rt.saveDependencyFilter(w, r, name, next.DependencyFilter) {
		return
	}
	if err := rt.gitSources.SetGitSourceDeploySettings(ctx, name, next.DeployPaths, next.DeployPathsIgnore, next.ReportStatus); err != nil {
		rt.internalError(w, "api: set git deploy settings failed", err, slog.String("name", name))
		return
	}
	rt.logger.Info("api: git deploy settings updated", slog.String("name", name), slog.Int("paths", len(next.DeployPaths)), slog.Int("paths_ignore", len(next.DeployPathsIgnore)), slog.Bool("report_status", next.ReportStatus))
	writeJSON(w, http.StatusOK, next)
}

// validateTriggerPatterns checks only the lists the request sets, so a lowered
// cap never blocks an unrelated edit of a source saved under the old cap.
func (rt *Router) validateTriggerPatterns(ctx context.Context, req setGitDeploySettingsRequest) error {
	lim := spec.RefPatternLimits{
		MaxPatterns:   rt.runtimeSettings.Limit(ctx, runtimesettings.KeyGitTriggerPatternsMax),
		MaxPatternLen: rt.runtimeSettings.Limit(ctx, runtimesettings.KeyGitTriggerPatternMaxLen),
		MaxListBytes:  rt.runtimeSettings.Limit(ctx, runtimesettings.KeyGitTriggerListMaxBytes),
	}
	if req.TagPattern != nil {
		if err := spec.ValidateRefPatterns(*req.TagPattern, lim); err != nil {
			return fmt.Errorf("tag_pattern: %w", err)
		}
	}
	if req.BranchPattern != nil {
		if err := spec.ValidateRefPatterns(*req.BranchPattern, lim); err != nil {
			return fmt.Errorf("branch_pattern: %w", err)
		}
	}
	return nil
}

func (rt *Router) saveTriggerPatterns(w http.ResponseWriter, r *http.Request, name string, prev store.GitSource, next gitDeploySettings) bool {
	setter, ok := rt.gitSources.(triggerPatternSetter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "trigger patterns are not available on this control plane")
		return false
	}
	if (prev.TagPattern != next.TagPattern || prev.BranchPattern != next.BranchPattern) &&
		rt.refuseBindMountApps(w, r, gitSourceApps(name, prev.AdditionalServices)...) {
		return false
	}
	if err := setter.SetGitSourceTriggerPatterns(r.Context(), name, next.TagPattern, next.BranchPattern); err != nil {
		rt.internalError(w, "api: set git source trigger patterns failed", err, slog.String("name", name))
		return false
	}
	if prev.TagPattern != next.TagPattern || prev.BranchPattern != next.BranchPattern {
		rt.auditTriggerPatterns(r, name, next)
	}
	return true
}

// auditTriggerPatterns records the pattern text, which is not secret, so a
// reviewer can see exactly which refs were allowed to deploy and when.
func (rt *Router) auditTriggerPatterns(r *http.Request, name string, next gitDeploySettings) {
	rt.auditGitSetting(r, name, AuditActionGitTriggerPatterns, map[string]any{"app": name, "tag_pattern": next.TagPattern, "branch_pattern": next.BranchPattern})
}

// auditGitSetting records one non-secret git source setting change.
func (rt *Router) auditGitSetting(r *http.Request, name, action string, detailMap map[string]any) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: git setting audit id failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	detail, _ := json.Marshal(detailMap)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWriteSensitive, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: git setting audit save failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}

func validateDeployPaths(s gitDeploySettings) error {
	if len(s.DeployPaths) > maxDeployPathGlobs || len(s.DeployPathsIgnore) > maxDeployPathGlobs {
		return fmt.Errorf("at most %d globs per list", maxDeployPathGlobs)
	}
	return pathfilter.Filter{Paths: s.DeployPaths, Ignore: s.DeployPathsIgnore}.Validate()
}

// skipPushForPaths applies the source's path and dependency filters to a push
// and records why. It returns a non-empty message when the push should not
// deploy. Unknown changed files or manifests let the push through.
func (rt *Router) skipPushForPaths(ctx context.Context, name string, gs store.GitSource, ref, before, after string, forced bool, inline []string) string {
	if !hasPushFilter(gs) || strings.HasPrefix(ref, "refs/tags/") {
		return ""
	}
	if why := rt.noFilterBaseline(ctx, name, forced); why != "" {
		rt.recordPushDecision(ctx, name, ref, after, repolayout.Verdict{Rebuild: true, Code: repolayout.CodeUnknown, Reason: "rebuild: " + why})
		return ""
	}
	files := inline
	if len(files) == 0 {
		fetched, err := rt.changedFilesFn(name, changeQuery{Base: before, Head: after})(ctx)
		if err != nil {
			rt.logger.Warn("api: git push webhook: changed files unavailable, deploying unfiltered", slog.String("name", name), slog.String("error", err.Error()))
		}
		files = fetched
	}
	v := sourcePushVerdict(gs, files, func(kept []string) repolayout.Verdict {
		return rt.dependencyVerdict(ctx, name, gs, after, gs.AppAuth, kept)
	})
	rt.recordPushDecision(ctx, name, ref, after, v)
	if v.Rebuild {
		return ""
	}
	return fmt.Sprintf("ignored: %s\n", v.Reason)
}

// noFilterBaseline says why the previous branch tip is not what is deployed,
// so a filter comparing against it could drop changes. Empty means it can.
func (rt *Router) noFilterBaseline(ctx context.Context, name string, forced bool) string {
	if forced {
		return "the branch was force pushed"
	}
	if rt.deployAttempts == nil {
		return ""
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		rt.logger.Warn("api: git push webhook: deploy history unavailable, deploying unfiltered", slog.String("name", name), slog.String("error", err.Error()))
		return "the deploy history could not be read"
	}
	if len(attempts) > 0 && attempts[0].Status != store.DeployAttemptStatusSucceeded {
		return "the last deploy did not succeed"
	}
	return ""
}

// AuditActionGitTriggerMode marks the audit row of a deploy-on-push change.
const AuditActionGitTriggerMode = "git_source.trigger_mode"

// triggerModeSetter is the optional store surface for the trigger mode.
type triggerModeSetter interface {
	SetGitSourceTriggerMode(ctx context.Context, serviceName, mode string) error
}

func (rt *Router) saveTriggerMode(w http.ResponseWriter, r *http.Request, name string, prev store.GitSource, mode string) bool {
	setter, ok := rt.gitSources.(triggerModeSetter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "trigger mode is not editable on this control plane")
		return false
	}
	if err := setter.SetGitSourceTriggerMode(r.Context(), name, mode); err != nil {
		rt.internalError(w, "api: set git source trigger mode failed", err, slog.String("name", name))
		return false
	}
	rt.auditGitSetting(r, name, AuditActionGitTriggerMode, map[string]any{"app": name, "from": effectiveGitSourceTriggerMode(prev.TriggerMode), "to": mode})
	return true
}

func (rt *Router) saveFetchExtras(w http.ResponseWriter, r *http.Request, name string, next gitDeploySettings) bool {
	setter, ok := rt.gitSources.(fetchExtrasSetter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "submodule and lfs fetch is not available on this control plane")
		return false
	}
	if err := setter.SetGitSourceFetchExtras(r.Context(), name, next.FetchSubmodules, next.FetchLFS); err != nil {
		rt.internalError(w, "api: set git fetch extras failed", err, slog.String("name", name))
		return false
	}
	rt.auditGitSetting(r, name, AuditActionGitFetchExtras, map[string]any{"app": name, "fetch_submodules": next.FetchSubmodules, "fetch_lfs": next.FetchLFS})
	return true
}

// withFetchExtras attaches gs's submodule and LFS options, with caps read
// live from runtime settings, to a source checkout context.
func (rt *Router) withFetchExtras(ctx context.Context, gs store.GitSource) context.Context {
	if !gs.FetchSubmodules && !gs.FetchLFS {
		return ctx
	}
	s := rt.runtimeSettings
	return sourcecache.WithExtras(ctx, sourcecache.Extras{
		Submodules:      gs.FetchSubmodules,
		LFS:             gs.FetchLFS,
		MaxDepth:        s.Limit(ctx, runtimesettings.KeyGitSubmodulesMaxDepth),
		MaxCount:        s.Limit(ctx, runtimesettings.KeyGitSubmodulesMaxCount),
		MaxBytes:        int64(s.Limit(ctx, runtimesettings.KeyGitSubmodulesMaxMB)) << 20,
		Timeout:         s.GitSubmodulesTimeout(ctx),
		CredentialHosts: s.List(ctx, runtimesettings.KeyGitSubmodulesAuthHosts),
		LFSHosts:        s.List(ctx, runtimesettings.KeyGitLFSHosts),
		AllowedCIDRs:    s.List(ctx, runtimesettings.KeyGitSubmodulesAllowedCIDRs),
	})
}
