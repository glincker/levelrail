package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/prpreview"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const maxPreviewTTLHours = 24 * 365

type previewLimitsResource struct {
	MaxPerApp int `json:"max_per_app"`
	MaxTotal  int `json:"max_total"`
	LiveTotal int `json:"live_total"`
	// Budget and reserved totals of all previews; a zero budget is off, and reserved is only summed when one is set.
	BudgetMemoryMiB int64 `json:"budget_memory_mib"`
	BudgetCPUMillis int64 `json:"budget_cpu_millis"`
	UsedMemoryMiB   int64 `json:"used_memory_mib"`
	UsedCPUMillis   int64 `json:"used_cpu_millis"`
}

type previewsOverviewResource struct {
	Limits   previewLimitsResource        `json:"limits"`
	PerApp   map[string]int               `json:"live_per_app"`
	Previews []previewEnvironmentResource `json:"previews"`
}

func countLivePreviews(all []store.PreviewEnvironment) (total int, perApp map[string]int) {
	perApp = map[string]int{}
	for _, p := range all {
		if p.Occupies() {
			total++
			perApp[p.AppName]++
		}
	}
	return total, perApp
}

// handleListAllPreviews handles GET /api/v1/previews: every preview of the
// apps the caller can read, plus limit usage across the platform.
func (rt *Router) handleListAllPreviews(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: list previews: resolve caller visibility", err)
		return
	}
	all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		rt.internalError(w, "api: list previews", err)
		return
	}
	settings, err := rt.previewEnvironments.ListPreviewAppSettings(ctx)
	if err != nil {
		rt.internalError(w, "api: list previews: settings", err)
		return
	}

	liveTotal, livePerApp := countLivePreviews(all)
	caps := rt.previewLimitsLive(ctx, store.PreviewAppSettings{})
	out := previewsOverviewResource{
		Limits:   previewLimitsResource{MaxPerApp: caps.MaxPerApp, MaxTotal: caps.MaxTotal, LiveTotal: liveTotal},
		PerApp:   map[string]int{},
		Previews: []previewEnvironmentResource{},
	}
	if budget := rt.previewBudget(ctx); budget != (prpreview.Cost{}) {
		used, err := rt.previewUsage(ctx, all, nil)
		if err != nil {
			rt.internalError(w, "api: list previews: budget usage", err)
			return
		}
		out.Limits.BudgetMemoryMiB, out.Limits.BudgetCPUMillis = budget.MiB(), budget.Millis()
		out.Limits.UsedMemoryMiB, out.Limits.UsedCPUMillis = used.MiB(), used.Millis()
	}
	for app, n := range livePerApp {
		if !filtered || canRead(app) {
			out.PerApp[app] = n
		}
	}
	for i := len(all) - 1; i >= 0; i-- {
		p := all[i]
		if filtered && !canRead(p.AppName) {
			continue
		}
		out.Previews = append(out.Previews, rt.toPreviewEnvironmentResource(ctx, p, rt.previewTTLFor(settings[p.AppName]), canRead))
	}
	out.Previews = pageQuery(w, r, out.Previews)
	writeJSON(w, http.StatusOK, out)
}

type previewPolicyResource struct {
	OnLimit           string `json:"on_limit"`
	AllowForkPreviews bool   `json:"allow_fork_previews"`
	TTLHours          int    `json:"ttl_hours"`
	EffectiveTTLHours int    `json:"effective_ttl_hours"`
	MaxPerApp         int    `json:"max_per_app"`
	LiveCount         int    `json:"live_count"`
	MaxTotal          int    `json:"max_total"`
	LiveTotal         int    `json:"live_total"`
	// MaxPreviews is the app's own cap override (0 uses the platform cap).
	MaxPreviews      int     `json:"max_previews"`
	MemoryLimit      string  `json:"memory_limit"`
	CPULimit         float64 `json:"cpu_limit"`
	EffectiveMemory  string  `json:"effective_memory"`
	EffectiveCPU     float64 `json:"effective_cpu"`
	IdleSleepMinutes int     `json:"idle_sleep_minutes"`
	// EffectiveIdleSleepMinutes is what applies after the platform default.
	EffectiveIdleSleepMinutes int    `json:"effective_idle_sleep_minutes"`
	DatabaseStrategy          string `json:"database_strategy"`
	SeedDatabase              string `json:"seed_database"`
	SeedMaskProfile           string `json:"seed_mask_profile"`
	// SeedUnmasked is true when the seed strategy copies real rows because no mask profile is set.
	SeedUnmasked     bool   `json:"seed_unmasked"`
	AllowForkSecrets bool   `json:"allow_fork_secrets"`
	GateBasicAuth    bool   `json:"gate_basic_auth"`
	GateUsername     string `json:"gate_username"`
	GatePasswordSet  bool   `json:"gate_password_set"`
	// GateGenerated says the password is the system generated one, so it can be revealed on request.
	GateGenerated  bool   `json:"gate_generated"`
	AllowIndexing  bool   `json:"allow_indexing"`
	MigrateCommand string `json:"migrate_command"`
	// MigrateTimeoutSeconds is the app's own bound (0 uses the platform default).
	MigrateTimeoutSeconds          int    `json:"migrate_timeout_seconds"`
	EffectiveMigrateTimeoutSeconds int    `json:"effective_migrate_timeout_seconds"`
	ImageTagTemplate               string `json:"image_tag_template"`
	HostTemplate                   string `json:"host_template"`
	WildcardDomain                 string `json:"wildcard_domain"`
	// ExcludeServices lists service keys a multi-service preview leaves out.
	ExcludeServices []string `json:"exclude_services"`
	// RequireLabel limits previews to pull requests with this label; empty builds every one.
	RequireLabel string `json:"require_label"`
	// TargetBranches, HeadInclude and HeadExclude are path.Match globs; RequireLabels is any-of.
	TargetBranches []string `json:"target_branches"`
	HeadInclude    []string `json:"head_include"`
	HeadExclude    []string `json:"head_exclude"`
	RequireLabels  []string `json:"require_labels"`
	// CatchMail gives each preview its own mail catcher and points its SMTP variables there.
	CatchMail bool `json:"catch_mail"`
	// RunWorkers starts worker processes in previews that have their own database; shared queues are not isolated.
	RunWorkers bool `json:"run_workers"`
	// GateKeptDomains lists preview hosts a change left alone because they have their own password.
	GateKeptDomains []string `json:"gate_kept_domains,omitempty"`
}

func (rt *Router) previewPolicyFor(ctx context.Context, appName string) (previewPolicyResource, error) {
	s := rt.previewSettings(ctx, appName)
	all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return previewPolicyResource{}, err
	}
	liveTotal, perApp := countLivePreviews(all)
	limits := rt.previewLimitsLive(ctx, s)
	memory, cpu := previewResourceLimits(rt.withPreviewSizeProfile(ctx, s))
	gateSet, gateGenerated := false, false
	if rt.secrets != nil {
		gateSet, _ = rt.secrets.Exists(ctx, previewGateSecretPrefix+appName, previewGateSecretKey)
		gateGenerated = gateSet && rt.previewGatePasswordIsGenerated(ctx, appName)
	}
	return previewPolicyResource{
		OnLimit: s.OnLimit, AllowForkPreviews: s.AllowForkPreviews, TTLHours: s.TTLHours,
		EffectiveTTLHours: int(rt.previewTTLFor(s) / time.Hour),
		MaxPerApp:         limits.MaxPerApp, LiveCount: perApp[appName],
		MaxTotal: limits.MaxTotal, LiveTotal: liveTotal,
		MaxPreviews: s.MaxPreviews, MemoryLimit: s.MemoryLimit, CPULimit: s.CPULimit,
		EffectiveMemory: memory, EffectiveCPU: cpu,
		IdleSleepMinutes: s.IdleSleepMinutes, EffectiveIdleSleepMinutes: previewIdleSleepMinutes(s),
		DatabaseStrategy: s.DatabaseStrategy, SeedDatabase: s.SeedDatabase, SeedMaskProfile: s.SeedMaskProfile,
		SeedUnmasked: s.DatabaseStrategy == store.PreviewDatabaseStrategySeed && s.SeedMaskProfile == "", AllowForkSecrets: s.AllowForkSecrets,
		GateBasicAuth: s.GateBasicAuth, GateUsername: s.GateUsername, GatePasswordSet: gateSet, GateGenerated: gateGenerated, AllowIndexing: s.AllowIndexing,
		MigrateCommand: s.MigrateCommand, MigrateTimeoutSeconds: s.MigrateTimeoutSeconds,
		EffectiveMigrateTimeoutSeconds: int(previewMigrateTimeoutOr(s, rt.previewMigratePlatformTimeout(ctx)) / time.Second), ImageTagTemplate: s.ImageTagTemplate,
		HostTemplate: s.HostTemplate, WildcardDomain: s.WildcardDomain,
		ExcludeServices: append([]string{}, splitExcludeServices(s.ExcludeServices)...), RequireLabel: s.RequireLabel,
		TargetBranches: nonNilStrings(s.TargetBranches), HeadInclude: nonNilStrings(s.HeadInclude),
		HeadExclude: nonNilStrings(s.HeadExclude), RequireLabels: nonNilStrings(s.RequireLabels),
		CatchMail: s.CatchMail, RunWorkers: s.RunWorkers,
	}, nil
}

// handleGetPreviewPolicy handles GET /api/v1/apps/{name}/preview-policy.
func (rt *Router) handleGetPreviewPolicy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	res, err := rt.previewPolicyFor(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get preview policy", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type setPreviewPolicyRequest struct {
	OnLimit           *string  `json:"on_limit,omitempty"`
	AllowForkPreviews *bool    `json:"allow_fork_previews,omitempty"`
	TTLHours          *int     `json:"ttl_hours,omitempty"`
	MaxPreviews       *int     `json:"max_previews,omitempty"`
	MemoryLimit       *string  `json:"memory_limit,omitempty"`
	CPULimit          *float64 `json:"cpu_limit,omitempty"`
	IdleSleepMinutes  *int     `json:"idle_sleep_minutes,omitempty"`
	DatabaseStrategy  *string  `json:"database_strategy,omitempty"`
	SeedDatabase      *string  `json:"seed_database,omitempty"`
	// SeedMaskProfile requires masked seed data: "default" uses the source database rules, empty turns it off.
	SeedMaskProfile  *string `json:"seed_mask_profile,omitempty"`
	AllowForkSecrets *bool   `json:"allow_fork_secrets,omitempty"`
	GateBasicAuth    *bool   `json:"gate_basic_auth,omitempty"`
	GateUsername     *string `json:"gate_username,omitempty"`
	// GatePassword is write-only; it is stored encrypted and never returned.
	GatePassword  *string `json:"gate_password,omitempty"`
	AllowIndexing *bool   `json:"allow_indexing,omitempty"`
	// MigrateCommand and ImageTagTemplate take an empty string to clear them.
	MigrateCommand        *string `json:"migrate_command,omitempty"`
	MigrateTimeoutSeconds *int    `json:"migrate_timeout_seconds,omitempty"`
	ImageTagTemplate      *string `json:"image_tag_template,omitempty"`
	// HostTemplate and WildcardDomain take an empty string to clear them.
	HostTemplate   *string `json:"host_template,omitempty"`
	WildcardDomain *string `json:"wildcard_domain,omitempty"`
	// ExcludeServices replaces the services a multi-service preview skips; empty clears it.
	ExcludeServices *[]string `json:"exclude_services,omitempty"`
	// RequireLabel sets the label a pull request needs before it gets a preview; empty clears it.
	RequireLabel *string `json:"require_label,omitempty"`
	// TargetBranches, HeadInclude and HeadExclude replace the branch globs; RequireLabels replaces the any-of label list.
	TargetBranches *[]string `json:"target_branches,omitempty"`
	HeadInclude    *[]string `json:"head_include,omitempty"`
	HeadExclude    *[]string `json:"head_exclude,omitempty"`
	RequireLabels  *[]string `json:"require_labels,omitempty"`
	CatchMail      *bool     `json:"catch_mail,omitempty"`
	RunWorkers     *bool     `json:"run_workers,omitempty"`
}

// handleSetPreviewPolicy handles PUT /api/v1/apps/{name}/preview-policy.
// Omitted fields keep their stored value.
func (rt *Router) handleSetPreviewPolicy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()

	var req setPreviewPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req == (setPreviewPolicyRequest{}) {
		writeError(w, http.StatusBadRequest, "at least one policy field is required")
		return
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	} else if err != nil {
		rt.internalError(w, "api: set preview policy: load git source", err)
		return
	}

	defer rt.previewPolicyLocks.lock(name)()
	s := rt.previewSettings(ctx, name)
	before := s
	if req.OnLimit != nil {
		if *req.OnLimit != store.PreviewOnLimitEvictOldest && *req.OnLimit != store.PreviewOnLimitReject && *req.OnLimit != store.PreviewOnLimitQueue {
			writeError(w, http.StatusBadRequest, "on_limit must be evict_oldest, reject or queue")
			return
		}
		s.OnLimit = *req.OnLimit
	}
	if req.AllowForkPreviews != nil {
		s.AllowForkPreviews = *req.AllowForkPreviews
	}
	if req.CatchMail != nil {
		s.CatchMail = *req.CatchMail
	}
	if req.TTLHours != nil {
		if *req.TTLHours < 0 || *req.TTLHours > maxPreviewTTLHours {
			writeError(w, http.StatusBadRequest, "ttl_hours must be between 0 and "+strconv.Itoa(maxPreviewTTLHours)+" (0 uses the platform default)")
			return
		}
		s.TTLHours = *req.TTLHours
	}
	if msg := rt.applyPreviewPolicyLifecycleFields(ctx, name, &s, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var changedSeed, resentSeed []string
	switch {
	case s.SeedDatabase == "":
	case s.SeedDatabase != before.SeedDatabase || s.DatabaseStrategy != before.DatabaseStrategy:
		changedSeed = []string{s.SeedDatabase}
	case req.SeedDatabase != nil:
		resentSeed = []string{s.SeedDatabase}
	}
	seedGrants, ok := rt.authorizeSeedSources(w, r, name, changedSeed, resentSeed)
	if !ok {
		return
	}
	if code, msg := rt.checkPreviewSeedMask(ctx, name, s); code != 0 {
		writeCodedError(w, code, "masking_rules_required", msg)
		return
	}
	if msg := rt.applyPreviewHostFields(ctx, name, &s, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := applyPreviewExcludeFields(gs, &s, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := applyPreviewLabelField(&s, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := applyPreviewTriggerFields(&s, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := applyPreviewWorkersField(*gs, &s, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := rt.previewEnvironments.SavePreviewAppSettings(ctx, s); err != nil {
		rt.internalError(w, "api: set preview policy: save", err)
		return
	}
	// Before any later step can fail. Off runs on every explicit request, so a repeat retries what an earlier one missed.
	var stopErr error
	if req.RunWorkers != nil && !*req.RunWorkers {
		stopErr = rt.stopPreviewWorkers(context.WithoutCancel(ctx), name)
	}
	if err := rt.recordSeedGrants(r, name, seedGrants); err != nil {
		rt.internalError(w, "api: set preview policy: record seed access", errors.Join(err, stopErr))
		return
	}
	kept, gerr := rt.applyPreviewGateHosts(ctx, name, req)
	if gerr != nil {
		rt.internalError(w, "api: set preview policy: update preview gates", errors.Join(gerr, stopErr), slog.String("name", name))
		return
	}
	if stopErr != nil {
		rt.internalError(w, "api: set preview policy: stop preview workers", stopErr, slog.String("name", name))
		return
	}
	rt.logger.Info("api: preview policy updated", slog.String("name", name), slog.String("on_limit", s.OnLimit),
		slog.Bool("allow_fork_previews", s.AllowForkPreviews), slog.Int("ttl_hours", s.TTLHours))

	res, err := rt.previewPolicyFor(ctx, name)
	if err != nil {
		rt.internalError(w, "api: set preview policy: reload", err)
		return
	}
	res.GateKeptDomains = kept
	writeJSON(w, http.StatusOK, res)
}

// applyPreviewGateHosts brings preview hosts in line with the saved policy and returns those left alone
// because they have their own password.
func (rt *Router) applyPreviewGateHosts(ctx context.Context, name string, req setPreviewPolicyRequest) ([]string, error) {
	var res gateResync
	var err error
	switch {
	case req.GatePassword != nil && *req.GatePassword != "":
		res, err = rt.setOperatorPreviewGatePassword(ctx, name, *req.GatePassword)
	case req.GateUsername != nil && rt.secrets != nil:
		res, err = rt.resyncPreviewGateUsername(ctx, name)
	}
	// Off runs on every explicit request, so a repeat retries what an earlier one could not remove.
	if err != nil || req.GateBasicAuth == nil || *req.GateBasicAuth {
		return res.kept, err
	}
	removed, kept, err := rt.removePreviewPasswordGates(ctx, name)
	rt.applyAccessChange(ctx, removed...)
	return kept, err
}

type approvePreviewRequest struct {
	Confirm bool `json:"confirm"`
	// HeadSHA is the commit the reviewer looked at; a newer push refuses the approval.
	HeadSHA string `json:"head_sha"`
	// ShareSecrets also gives this one deploy the app's environment
	// variables, secrets and preview overrides; off by default.
	ShareSecrets bool `json:"share_secrets"`
}

type approvePreviewResponse struct {
	Status string `json:"status"`
}

// handleApprovePreviewEnvironment handles POST
// /api/v1/apps/{name}/previews/{number}/approve: deploys a held fork pull
// request once. It requires an explicit confirm because the deployed code
// runs with the app's environment variables and secrets.
func (rt *Router) handleApprovePreviewEnvironment(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()
	prNumber, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "pr number must be an integer")
		return
	}
	var req approvePreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm must be true: approving runs the fork's code on this server")
		return
	}
	if req.HeadSHA == "" {
		writeError(w, http.StatusBadRequest, "head_sha is required: name the commit you reviewed")
		return
	}
	if rt.builder == nil {
		writeError(w, http.StatusNotImplemented, "git push deploys are not configured on this control plane")
		return
	}

	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: approve preview: load git source", err)
		return
	}

	preview, status, msg := rt.claimApprovedPreview(ctx, name, prNumber, req.HeadSHA)
	if preview == nil {
		writeError(w, status, msg)
		return
	}

	baseRef := gs.Branch
	if baseRef == "" {
		baseRef = webhook.DefaultBranch
	}
	ev := webhook.PullRequestEvent{
		Action: webhook.PullRequestSynchronize, Number: prNumber, HeadRef: preview.Branch, HeadSHA: preview.HeadSHA,
		BaseRef: baseRef, HeadRepoFullName: preview.HeadRepo,
	}
	rt.previewDeploys.Add(1)
	go func() { //nolint:gosec // deliberately outlives the request: a build can take minutes, same as the webhook path
		defer rt.previewDeploys.Done()
		dctx := context.WithoutCancel(ctx)
		if req.ShareSecrets {
			dctx = withForkSecretsApproved(dctx)
		}
		rt.deployPreviewEnvironment(dctx, name, *gs, ev, true)
	}()
	writeJSON(w, http.StatusAccepted, approvePreviewResponse{Status: store.PreviewStatusDeploying})
}

// claimApprovedPreview moves a held preview to deploying under the admission
// lock, so a double click cannot start two deploys and the cap still applies.
func (rt *Router) claimApprovedPreview(ctx context.Context, name string, prNumber int, reviewedSHA string) (*store.PreviewEnvironment, int, string) {
	rt.previewAdmitMu.Lock()
	defer rt.previewAdmitMu.Unlock()

	preview, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, name, prNumber)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		return nil, http.StatusNotFound, "no preview environment found for this pull request"
	}
	if err != nil {
		rt.logger.Error("api: approve preview: load failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil, http.StatusInternalServerError, "internal error"
	}
	if preview.Status != store.PreviewStatusAwaitingApproval {
		return nil, http.StatusConflict, "this preview is not waiting for approval"
	}
	if preview.HeadSHA != reviewedSHA {
		return nil, http.StatusConflict, "the pull request has a different commit than the one you reviewed: review " + preview.HeadSHA + " and approve again"
	}
	reason, err := rt.admitPreview(ctx, name, preview, rt.previewSettings(ctx, name))
	if err != nil {
		rt.logger.Error("api: approve preview: limit check failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil, http.StatusInternalServerError, "internal error"
	}
	if reason != "" {
		return nil, http.StatusConflict, reason
	}
	preview.Status, preview.StatusReason = store.PreviewStatusDeploying, ""
	preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); err != nil {
		rt.logger.Error("api: approve preview: mark deploying failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil, http.StatusInternalServerError, "internal error"
	}
	return preview, 0, ""
}

// previewGatePasswordIsGenerated reports the marker only, never the value.
func (rt *Router) previewGatePasswordIsGenerated(ctx context.Context, appName string) bool {
	flag, err := rt.secrets.Resolve(ctx, previewGateSecretPrefix+appName, previewGateGeneratedKey)
	return err == nil && flag == "1"
}
