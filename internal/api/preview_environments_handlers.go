package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// previewEnvironmentResource is the wire shape for one preview
// environment, GET /api/v1/apps/{name}/previews's own list element.
type previewEnvironmentResource struct {
	AppName      string `json:"app_name"`
	PRNumber     int    `json:"pr_number"`
	PreviewAppID string `json:"preview_app_id"`
	Branch       string `json:"branch"`
	HeadSHA      string `json:"head_sha"`
	Domain       string `json:"domain,omitempty"`
	// Gated is true when the preview's domain currently requires sign-in.
	// A flag only, never the credentials. Omitted when unknown (lookup failed
	// or no domain) so clients never read a failure as public.
	Gated        *bool  `json:"gated,omitempty"`
	Status       string `json:"status"`
	StatusReason string `json:"status_reason,omitempty"`
	// State is the one word to show: running, not_running, asleep, stopped, expiring, removing,
	// removal_failed, or the status of a preview that is not live. Omitted when it cannot be told.
	State string `json:"state,omitempty"`
	// MailURL is the dashboard page of the preview's mail inbox, only for a caller who may read it.
	MailURL   string `json:"mail_url,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Stale reports whether this preview is old enough that
	// SweepStalePreviewEnvironments would tear it down on its next tick:
	// UpdatedAt older than effectivePreviewTTL. A malformed UpdatedAt
	// (should never happen; every write goes through
	// time.Now().UTC().Format(time.RFC3339Nano)) is reported as not
	// stale rather than guessed at.
	Stale bool `json:"stale"`
	// ExpiresAt is when the TTL sweep will remove this preview if it stays
	// untouched: UpdatedAt plus the app's effective TTL.
	ExpiresAt string `json:"expires_at,omitempty"`
	// Extended reports an operator-granted extension past the TTL.
	Extended bool `json:"extended"`
	// Stopped is true while every service of the preview is suspended; the row keeps its status.
	Stopped bool `json:"stopped"`
	// IsFork marks a pull request from another repository; HeadRepo names it.
	IsFork   bool   `json:"is_fork"`
	HeadRepo string `json:"head_repo,omitempty"`
	// EphemeralDatabases is every disposable, preview-scoped database
	// instance provisioned for this preview (spec.Database.EphemeralInPreviews),
	// empty when the app declares no such database or none opted in.
	EphemeralDatabases []previewEphemeralDatabaseResource `json:"ephemeral_databases,omitempty"`
	// DatabaseIsolations is every isolated credential (a Postgres role,
	// or a Redis ACL user) provisioned on an existing database for this
	// preview (spec.Database.IsolatedInPreviews), empty when none opted
	// in.
	DatabaseIsolations []previewDatabaseIsolationResource `json:"database_isolations,omitempty"`
	// DatabasesUnknown is true when either list could not be read, so an empty one does not mean none.
	DatabasesUnknown bool `json:"databases_unknown,omitempty"`
}

// previewDatabaseIsolationResource is previewEnvironmentResource's own
// DatabaseIsolations element: store.PreviewDatabaseIsolation's wire
// shape. Isolated is always true here (only isolations that exist are
// ever listed); the field lets a frontend render a fixed "isolated:
// true/false" badge without a separate lookup. The credential's
// password is never returned, only its role/user name and where its
// secret lives.
type previewDatabaseIsolationResource struct {
	SourceKey    string `json:"source_key"`
	DatabaseName string `json:"database_name"`
	RoleName     string `json:"role_name"`
	Isolated     bool   `json:"isolated"`
	Status       string `json:"status"`
	StatusReason string `json:"status_reason,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// previewEphemeralDatabaseResource is previewEnvironmentResource's own
// EphemeralDatabases element: store.PreviewEphemeralDatabase's wire
// shape plus a live Ready status computed from the underlying
// database.Controller's own reconcile conditions
// (GetConditions/databaseControllerName), the same "status computed at
// response time, not persisted" shape databaseListResource already
// establishes for an ordinary managed database: this row's own Status
// column only ever tracks provisioned/teardown_failed, never whether the
// container is actually up.
type previewEphemeralDatabaseResource struct {
	SourceKey    string           `json:"source_key"`
	DatabaseName string           `json:"database_name"`
	Engine       string           `json:"engine"`
	Version      string           `json:"version"`
	Status       string           `json:"status"`
	StatusReason string           `json:"status_reason,omitempty"`
	Ready        appStatusSummary `json:"ready"`
	CreatedAt    string           `json:"created_at"`
	UpdatedAt    string           `json:"updated_at"`
}

// toPreviewEnvironmentResource builds the wire shape. canRead decides whether the caller gets the mail link.
func (rt *Router) toPreviewEnvironmentResource(ctx context.Context, p store.PreviewEnvironment, ttl time.Duration, canRead func(string) bool) previewEnvironmentResource {
	stale := false
	expiresAt := ""
	idleRemoval, idlePending := rt.previewIdleRemoval(ctx, p)
	if previewRemovalPending(p) {
		// Its removal already started, so there is no expiry left to wait for.
		idlePending = false
	} else if expires, ok := previewExpiry(p, ttl); ok {
		stale = time.Now().After(expires)
		if idlePending {
			// The sweep holds the lifetime check back until the notice ran out.
			expires = idleRemoval
		}
		expiresAt = expires.UTC().Format(time.RFC3339)
	}
	services, servicesErr := rt.previewServices(ctx, p.PreviewAppID)
	if servicesErr != nil {
		rt.logger.Warn("api: preview state: list services failed", slog.String("error", servicesErr.Error()), slog.String("preview_app", p.PreviewAppID))
	}
	reason := rt.currentPreviewReason(ctx, p)
	databases, databasesKnown := rt.listPreviewEphemeralDatabaseResources(ctx, p.ID)
	isolations, isolationsKnown := rt.listPreviewDatabaseIsolationResources(ctx, p.ID)
	return previewEnvironmentResource{
		AppName: p.AppName, ExpiresAt: expiresAt, Extended: p.ExtendedUntil != "", IsFork: p.IsFork, HeadRepo: p.HeadRepo,
		PRNumber: p.PRNumber, PreviewAppID: p.PreviewAppID, Branch: p.Branch, HeadSHA: p.HeadSHA,
		Domain: p.Domain, Status: p.Status, StatusReason: reason,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Stale: stale,
		Stopped:            servicesErr == nil && allSuspended(services),
		State:              rt.previewState(ctx, p, reason, services, servicesErr == nil, stale || idlePending),
		MailURL:            previewMailURLFor(services, canRead),
		EphemeralDatabases: databases,
		DatabaseIsolations: isolations,
		DatabasesUnknown:   !databasesKnown || !isolationsKnown,
	}
}

// listPreviewDatabaseIsolationResources loads p's database isolations.
// A load failure is logged and reported as ok false rather than failing
// the whole preview list response, like listPreviewEphemeralDatabaseResources.
func (rt *Router) listPreviewDatabaseIsolationResources(ctx context.Context, previewEnvironmentID string) (out []previewDatabaseIsolationResource, ok bool) {
	rows, err := rt.previewEnvironments.ListPreviewDatabaseIsolationsByPreview(ctx, previewEnvironmentID)
	if err != nil {
		rt.logger.Error("api: list preview database isolations failed", slog.String("error", err.Error()), slog.String("preview_environment_id", previewEnvironmentID))
		return nil, false
	}
	for _, r := range rows {
		out = append(out, previewDatabaseIsolationResource{
			SourceKey: r.SourceKey, DatabaseName: r.DatabaseName, RoleName: r.RoleName, Isolated: true,
			Status: r.Status, StatusReason: r.StatusReason, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
	}
	return out, true
}

// listPreviewEphemeralDatabaseResources loads p's ephemeral databases
// and their live readiness in one batched conditions query
// (GetConditionsForControllers), the same shape handleListDatabases
// already uses to avoid an N+1 GetConditions call per database. A load
// failure is logged and reported as ok false rather than failing the
// whole preview list response, so a caller never reads it as none.
func (rt *Router) listPreviewEphemeralDatabaseResources(ctx context.Context, previewEnvironmentID string) (out []previewEphemeralDatabaseResource, ok bool) {
	dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, previewEnvironmentID)
	if err != nil {
		rt.logger.Error("api: list preview ephemeral databases failed", slog.String("error", err.Error()), slog.String("preview_environment_id", previewEnvironmentID))
		return nil, false
	}
	if len(dbs) == 0 {
		return nil, true
	}

	controllerNames := make([]string, len(dbs))
	for i, d := range dbs {
		controllerNames[i] = databaseControllerName(d.DatabaseName)
	}
	conditionsByController, err := rt.deploys.GetConditionsForControllers(ctx, controllerNames)
	if err != nil {
		rt.logger.Error("api: list preview ephemeral databases: batch load conditions failed", slog.String("error", err.Error()), slog.String("preview_environment_id", previewEnvironmentID))
		conditionsByController = nil
	}

	for _, d := range dbs {
		out = append(out, previewEphemeralDatabaseResource{
			SourceKey: d.SourceKey, DatabaseName: d.DatabaseName, Engine: d.Engine, Version: d.Version,
			Status: d.Status, StatusReason: secretmask.Mask(d.StatusReason),
			Ready:     summarizeAppConditions(conditionsByController[databaseControllerName(d.DatabaseName)]),
			CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		})
	}
	return out, true
}

// handleListPreviewEnvironments handles GET /api/v1/apps/{name}/previews.
// Always 200 with an empty array for an app with no previews (never
// connected a git source, previews not enabled, or none open), matching
// GET .../secrets and every other list-shaped route in this package:
// there is no "not found" case for a list, only an empty one.
func (rt *Router) handleListPreviewEnvironments(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	limit, offset := pageWindow(r, ctxListMaxLimit(r.Context()))
	previews, err := rt.previewEnvironments.ListPreviewEnvironmentsByAppPage(r.Context(), name, limit, offset)
	total, cerr := rt.previewEnvironments.CountPreviewEnvironmentsByApp(r.Context(), name)
	if err == nil {
		err = cerr
	}
	if err != nil {
		rt.internalError(w, "api: list preview environments failed", err, slog.String("name", name))
		return
	}
	setTotalCount(w, total)
	ttl := rt.previewTTLFor(rt.previewSettings(r.Context(), name))
	domains := make([]string, 0, len(previews))
	for _, p := range previews {
		if p.Domain != "" {
			domains = append(domains, p.Domain)
		}
	}
	// A failed lookup omits the flag rather than claiming public.
	gated, err := rt.previewEnvironments.GatedDomains(r.Context(), domains)
	if err != nil {
		rt.logger.Warn("api: preview gate lookup failed", slog.String("name", name), slog.String("error", err.Error()))
	}
	canRead := rt.previewMailReader(r)
	out := make([]previewEnvironmentResource, 0, len(previews))
	for _, p := range previews {
		res := rt.toPreviewEnvironmentResource(r.Context(), p, ttl, canRead)
		if err == nil && p.Domain != "" {
			g := gated[p.Domain]
			res.Gated = &g
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleTeardownPreviewEnvironment handles POST
// /api/v1/apps/{name}/previews/{number}/teardown: the manual safety net
// alongside the pull-request-closed webhook's own automatic teardown,
// for a preview an operator wants gone right now (a stuck build, a
// mistakenly-left-open PR, or the automatic teardown's own partial
// failure needing a retry). Same teardownPreviewRecord implementation
// the webhook path uses, so a manual and an automatic teardown can never
// diverge in behavior.
func (rt *Router) handleTeardownPreviewEnvironment(w http.ResponseWriter, r *http.Request) {
	// teardownPreviewRecord's message embeds preview.PreviewAppID, built
	// from a webhook-sourced PR number (previewAppName in
	// preview_environments.go): an explicit text/plain content type stops
	// a client from ever MIME-sniffing this body as HTML, the same
	// mitigation handleGitPushWebhook applies for its own webhook-derived
	// response text.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")

	name := r.PathValue("name")
	prNumber, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "pr number must be an integer")
		return
	}

	preview, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(r.Context(), name, prNumber)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "no preview environment found for this pull request")
		return
	}
	if err != nil {
		rt.internalError(w, "api: teardown preview environment: load failed", err, slog.String("name", name), slog.Int("pr_number", prNumber))
		return
	}

	status, message := rt.teardownPreviewRecord(r.Context(), *preview)
	w.WriteHeader(status)
	if _, err := w.Write([]byte(message)); err != nil {
		rt.logger.Warn("api: teardown preview environment: failed to write response body", slog.String("error", err.Error()), slog.String("name", name))
	}
}

// setPreviewSettingsRequest is PUT /api/v1/apps/{name}/preview-settings's
// body: two independent opt-in toggles, deliberately their own tiny
// endpoint rather than fields on PUT .../git-source's already-large
// connect/edit form (GitSourceCard.tsx already sits well past this
// codebase's own per-file line budget), so enabling either needs no
// round-trip through every other git-source field. Both fields are
// optional pointers, not plain bools: nil means "leave the currently
// stored value unchanged," the same "omitted means unchanged" shape
// setGitSourceRequest.Token already establishes for one field in this
// same package, so toggling one setting can never silently reset the
// other back to false.
type setPreviewSettingsRequest struct {
	Enabled        *bool `json:"enabled,omitempty"`
	PostPRComments *bool `json:"post_pr_comments,omitempty"`
	// PRCommentCommands and PRCommentCommandsForks gate /levelrail pull
	// request comment commands (pr_comment_commands.go). Both default to off.
	PRCommentCommands      *bool `json:"pr_comment_commands,omitempty"`
	PRCommentCommandsForks *bool `json:"pr_comment_commands_forks,omitempty"`
}

// previewSettingsResource is PUT /api/v1/apps/{name}/preview-settings's
// response: the git source's resulting preview settings after applying
// whichever of setPreviewSettingsRequest's fields were sent, reloaded
// from the store rather than echoed back, so a request that only touches
// one field still reports the other's real current value.
type previewSettingsResource struct {
	Enabled                bool `json:"enabled"`
	PostPRComments         bool `json:"post_pr_comments"`
	PRCommentCommands      bool `json:"pr_comment_commands"`
	PRCommentCommandsForks bool `json:"pr_comment_commands_forks"`
}

// handleSetPreviewEnabled handles PUT
// /api/v1/apps/{name}/preview-settings. Requires a git source to
// already be connected: a preview has nothing to build from otherwise.
func (rt *Router) handleSetPreviewEnabled(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()

	var req setPreviewSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Enabled == nil && req.PostPRComments == nil && req.PRCommentCommands == nil && req.PRCommentCommandsForks == nil {
		writeError(w, http.StatusBadRequest, "enabled, post_pr_comments, pr_comment_commands or pr_comment_commands_forks is required")
		return
	}

	if req.Enabled != nil {
		if err := rt.gitSources.SetGitSourcePreviewEnabled(ctx, name, *req.Enabled); errors.Is(err, store.ErrGitSourceNotFound) {
			writeError(w, http.StatusNotFound, "no git source connected for this app")
			return
		} else if err != nil {
			rt.internalError(w, "api: set preview enabled failed", err, slog.String("name", name))
			return
		}
	}
	if req.PostPRComments != nil {
		if err := rt.gitSources.SetGitSourcePostPRComments(ctx, name, *req.PostPRComments); errors.Is(err, store.ErrGitSourceNotFound) {
			writeError(w, http.StatusNotFound, "no git source connected for this app")
			return
		} else if err != nil {
			rt.internalError(w, "api: set preview pr comments failed", err, slog.String("name", name))
			return
		}
	}

	for _, c := range []struct {
		val *bool
		set func(context.Context, string, bool) error
		key string
	}{
		{req.PRCommentCommands, rt.prCommentCommands.SetGitSourcePRCommentCommands, "pr_comment_commands"},
		{req.PRCommentCommandsForks, rt.prCommentCommands.SetGitSourcePRCommentCommandsForks, "pr_comment_commands_forks"},
	} {
		if c.val == nil {
			continue
		}
		if err := c.set(ctx, name, *c.val); errors.Is(err, store.ErrGitSourceNotFound) {
			writeError(w, http.StatusNotFound, "no git source connected for this app")
			return
		} else if err != nil {
			rt.internalError(w, "api: set "+c.key+" failed", err, slog.String("name", name))
			return
		}
		rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: appEventPRCommand, Title: "Pull request commands setting changed", Detail: fmt.Sprintf("%s=%t", c.key, *c.val)})
	}

	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		rt.internalError(w, "api: set preview settings: reload git source failed", err, slog.String("name", name))
		return
	}

	rt.logger.Info("api: preview settings updated", slog.String("name", name), slog.Bool("enabled", gs.PreviewEnabled), slog.Bool("post_pr_comments", gs.PostPRComments))
	writeJSON(w, http.StatusOK, previewSettingsResource{Enabled: gs.PreviewEnabled, PostPRComments: gs.PostPRComments, PRCommentCommands: gs.PRCommentCommands, PRCommentCommandsForks: gs.PRCommentCommandsForks})
}
