package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/gitsshkey"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// gitSourceDatabaseNamePattern mirrors internal/spec's own unexported
// nameLike: lowercase alphanumeric and hyphens, since a database key
// here becomes a desired_databases.name component the same way an
// app.yaml database key does.
var gitSourceDatabaseNamePattern = lazyre.New(`^[a-z][a-z0-9-]*$`)

// GitSourceStore is the store surface the git source handlers need.
// *store.DB satisfies this structurally.
type GitSourceStore interface {
	SaveGitSource(ctx context.Context, g store.GitSource) error
	SaveGitSourceWithAppAuth(ctx context.Context, g store.GitSource, appAuth bool) error
	RepointGitSource(ctx context.Context, was, next store.GitSource, head string, at time.Time) error
	GetGitSource(ctx context.Context, serviceName string) (*store.GitSource, error)
	DeleteGitSource(ctx context.Context, serviceName string) error
	// ListGitSources backs GET /api/v1/apps/git-sources: every connected
	// source's service name, repo URL and branch, filtered to the
	// caller's visible apps by handleListGitSources itself (callerAppVisibility),
	// the same shape handleListApps already uses for its own bulk list.
	ListGitSources(ctx context.Context) ([]store.GitSourceSummary, error)
	// SetGitSourcePreviewEnabled backs PUT
	// /api/v1/apps/{name}/preview-settings (preview_environments_handlers.go):
	// the opt-in toggle for preview environments per pull request.
	SetGitSourceStaticSPA(ctx context.Context, serviceName string, enabled bool) error
	SetGitSourcePreviewEnabled(ctx context.Context, serviceName string, enabled bool) error
	// SetGitSourcePostPRComments backs the same PUT
	// /api/v1/apps/{name}/preview-settings route: the opt-in toggle for
	// posting a GitHub PR comment/commit status about a preview deploy.
	SetGitSourcePostPRComments(ctx context.Context, serviceName string, enabled bool) error
	// SetGitSourceDeploySettings backs PUT
	// /api/v1/apps/{name}/git-source/deploy-settings: push path filters
	// and forge status reporting.
	SetGitSourceDeploySettings(ctx context.Context, serviceName string, paths, pathsIgnore []string, reportStatus bool) error
	// SetGitSourceBuild backs PUT /api/v1/apps/{name}/git-source/build.
	SetGitSourceBuild(ctx context.Context, serviceName, buildType, buildPath, baseDirectory, buildCommand, publishDir string) error
	// SetGitSourceAppAuth records whether stored-source flows may use the GitHub App.
	SetGitSourceAppAuth(ctx context.Context, serviceName string, allowed bool) error
}

// GitSourceSecrets is the surface a git source's connect flow and the
// git-push webhook route (git_webhook.go) both need from
// internal/secrets.Manager: unlike SecretSetter and BackupSecretsSetter
// (write-only, a secret's value never resolved back through internal/api
// at all), this package genuinely does call Resolve, but only for its
// own server-side use, HMAC-verifying an incoming webhook and
// authenticating a git clone, never to populate an HTTP response body.
// See handleSetGitSource's and handleGitPushWebhook's own doc comments
// for that boundary; *secrets.Manager satisfies this structurally.
type GitSourceSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
}

// gitSourceTokenKey and gitSourceSecretKey are the internal/secrets
// envKeys a git source's two credentials are stored under, within the
// DEK store.GitSourceSecretsKey(name) namespaces (that function's own
// doc comment covers why this is a distinct namespace from the app's
// real runtime env secrets). Mirrors backup_targets.go's own literal
// "access_key_id"/"secret_access_key" convention: named constants here
// rather than inline strings only because both are referenced from two
// files (this one and git_webhook.go).
const (
	gitSourceTokenKey  = "deploy_token"
	gitSourceSecretKey = "webhook_secret"
)

// gitSourceResource is the wire shape for a connected git source.
// WebhookSecret is the one field that's ever populated on the way out: a
// generated-at-connect-time (or generated-at-rotation-time) value,
// present only in handleSetGitSource's own create-time response and
// handleRotateGitSourceWebhookSecret's response (never on GET, never on
// an update PUT), the same "shown once, at mint time" shape handleCreateNodeJoinToken's own
// plaintext token response already establishes for a different
// generated-once credential in this codebase. Unlike a node join token,
// this value is also kept (envelope-encrypted) for later use, since this
// package must go on verifying it against every subsequent push; a join
// token by contrast only ever needs a hash, because it's checked once,
// at exchange time, not on an ongoing basis.
type gitSourceResource struct {
	ServiceName string `json:"service_name"`
	RepoURL     string `json:"repo_url"`
	Branch      string `json:"branch"`
	BuildType   string `json:"build_type"`
	BuildPath   string `json:"build_path,omitempty"`
	// ComposePath is set only for a compose app source.
	ComposePath string `json:"compose_path,omitempty"`
	// BaseDirectory is the build context relative to the repository root;
	// empty means the root. BuildPath is always relative to the repository
	// root too.
	BaseDirectory      string                          `json:"base_directory,omitempty"`
	BuildCommand       string                          `json:"build_command,omitempty"`
	PublishDir         string                          `json:"publish_dir,omitempty"`
	StaticSPA          bool                            `json:"static_spa"`
	ResolvedBuild      gitSourceResolvedBuild          `json:"resolved_build"`
	BuildArgs          map[string]string               `json:"build_args,omitempty"`
	BuildSecretNames   []string                        `json:"build_secret_names,omitempty"`
	AdditionalServices map[string]store.GitSourceBuild `json:"additional_services,omitempty"`
	// Services is an app.yaml-style services: map (store.GitSource.Services's
	// own doc comment): when set, a push fans out through the same
	// deploy.Pipeline.DeploySpec logic POST .../deploy-spec uses, instead
	// of the AdditionalServices walk. Mutually exclusive with
	// AdditionalServices, see validateGitSourceServices.
	Services map[string]spec.Service `json:"services,omitempty"`
	// Databases is an app.yaml-style databases: map (store.GitSource.Databases's
	// own doc comment): a pull request deploy reads it to decide which
	// databases get a disposable, preview-scoped instance of their own
	// (spec.Database.EphemeralInPreviews), independent of Services.
	Databases map[string]spec.Database `json:"databases,omitempty"`
	// TriggerMode mirrors store.GitSource.TriggerMode: spec.TriggerModePush
	// (default) or spec.TriggerModeRelease, see
	// normalizeGitSourceTriggerMode.
	TriggerMode   string `json:"trigger_mode"`
	HasToken      bool   `json:"has_token"`
	WebhookURL    string `json:"webhook_url"`
	WebhookSecret string `json:"webhook_secret,omitempty"`
	// WebhookSecretGraceUntil is when the previous secret stops verifying, set only while that window is open. The old secret itself is never returned.
	WebhookSecretGraceUntil string `json:"webhook_secret_grace_until,omitempty"`
	// PreviewEnabled mirrors store.GitSource.PreviewEnabled: read-only
	// here, set via PUT /api/v1/apps/{name}/preview-settings
	// (preview_environments_handlers.go), not this resource's own PUT.
	PreviewEnabled bool `json:"preview_enabled"`
	// PostPRComments mirrors store.GitSource.PostPRComments: same
	// read-only-here, set-via-preview-settings shape as PreviewEnabled
	// above.
	PostPRComments bool `json:"post_pr_comments"`
	// PRCommentCommands and PRCommentCommandsForks mirror the store fields,
	// set via the same preview-settings route. Off by default.
	PRCommentCommands      bool `json:"pr_comment_commands"`
	PRCommentCommandsForks bool `json:"pr_comment_commands_forks"`
	// DeployPaths, DeployPathsIgnore and ReportStatus mirror the store
	// fields of the same names, set via PUT .../git-source/deploy-settings.
	DeployPaths       []string `json:"deploy_paths"`
	DeployPathsIgnore []string `json:"deploy_paths_ignore"`
	ReportStatus      bool     `json:"report_status"`
	// WaitForCI and CIRequiredChecks mirror the store fields, set via
	// PUT .../git-source/deploy-settings.
	WaitForCI        bool     `json:"wait_for_ci"`
	CIRequiredChecks []string `json:"ci_required_checks"`
	// TagPattern and BranchPattern narrow which refs deploy, set via the same route.
	TagPattern    string `json:"tag_pattern"`
	BranchPattern string `json:"branch_pattern"`
	// DependencyFilter skips pushes that touch nothing the app depends on.
	DependencyFilter bool `json:"dependency_filter"`
	// AppAuth is false when a team scoped caller set the source, so
	// background flows never clone it with the GitHub App.
	AppAuth bool `json:"app_auth"`
	// FetchSubmodules and FetchLFS make builds fetch submodules and LFS objects.
	FetchSubmodules bool      `json:"fetch_submodules"`
	FetchLFS        bool      `json:"fetch_lfs"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	// WebhookURLWarning is private_address or no_public_url when WebhookURL
	// cannot be reached by a git host; WebhookURLSource says where it came from.
	WebhookURLWarning string `json:"webhook_url_warning,omitempty"`
	WebhookURLSource  string `json:"webhook_url_source,omitempty"`
	// WebhookRegistration is the outcome of registering the webhook on the provider.
	WebhookRegistration *gitWebhookRegistrationResource `json:"webhook_registration,omitempty"`
	// Poll is the missed-webhook poller's view of this source.
	Poll *gitPollStatusResource `json:"poll,omitempty"`
	// ConnectionID is the provider connection the repository was picked from; empty for a pasted URL.
	ConnectionID string `json:"connection_id,omitempty"`
	// Connection is that connection's state, including needs_reconnect once it was removed.
	Connection *gitSourceConnectionResource `json:"connection,omitempty"`
}

// gitSourceWebhookPath is the relative API path GitHub's own webhook
// config points at for name: POST /api/v1/webhooks/github/{name}
// (router.go).
func gitSourceWebhookPath(name string) string {
	return "/api/v1/webhooks/github/" + name
}

// gitSourceWebhookURL resolves name's webhook URL to an absolute one
// using controlPlaneBaseURL, the same store.IngressSettings.PrimaryDomain
// source of truth every git provider connect flow already uses for its
// own callback URL (control_plane_base_url.go). Falls back to the bare
// relative path when no primary domain is configured: the frontend still
// prepends window.location.origin for display in that case, but the CLI
// and any other non-browser caller have no such fallback of their own, so
// this is the best answer available without an operator-configured
// origin.
func (rt *Router) gitSourceWebhookURL(ctx context.Context, name string) string {
	return rt.gitSourceWebhookStatus(ctx, name).URL
}

func toGitSourceResource(g store.GitSource, hasToken bool, webhookURL string) gitSourceResource {
	return gitSourceResource{
		ServiceName:            g.ServiceName,
		RepoURL:                maskRepoURL(g.RepoURL),
		Branch:                 g.Branch,
		BuildType:              g.BuildType,
		BuildPath:              g.BuildPath,
		ComposePath:            g.ComposePath,
		BaseDirectory:          g.BaseDirectory,
		BuildCommand:           g.BuildCommand,
		PublishDir:             g.PublishDir,
		StaticSPA:              g.StaticSPA,
		ResolvedBuild:          resolveGitSourceBuild(g.BuildType, g.BaseDirectory, g.BuildPath, g.BuildCommand, g.PublishDir),
		BuildArgs:              g.BuildArgs,
		BuildSecretNames:       g.BuildSecrets,
		AdditionalServices:     g.AdditionalServices,
		Services:               g.Services,
		Databases:              g.Databases,
		TriggerMode:            effectiveGitSourceTriggerMode(g.TriggerMode),
		HasToken:               hasToken,
		WebhookURL:             webhookURL,
		PreviewEnabled:         g.PreviewEnabled,
		PostPRComments:         g.PostPRComments,
		PRCommentCommands:      g.PRCommentCommands,
		PRCommentCommandsForks: g.PRCommentCommandsForks,
		DeployPaths:            nonNilPaths(g.DeployPaths),
		DeployPathsIgnore:      nonNilPaths(g.DeployPathsIgnore),
		ReportStatus:           g.ReportStatus,
		WaitForCI:              g.WaitForCI,
		CIRequiredChecks:       nonNilPaths(g.CIRequiredChecks),
		DependencyFilter:       g.DependencyFilter,
		TagPattern:             g.TagPattern,
		BranchPattern:          g.BranchPattern,
		ConnectionID:           g.ConnectionID,
		AppAuth:                g.AppAuth,
		FetchSubmodules:        g.FetchSubmodules,
		FetchLFS:               g.FetchLFS,
		CreatedAt:              g.CreatedAt,
		UpdatedAt:              g.UpdatedAt,
	}
}

// setGitSourceRequest is PUT /api/v1/apps/{name}/git-source's body.
type setGitSourceRequest struct {
	RepoURL string `json:"repo_url"`
	// Branch defaults to webhook.DefaultBranch when empty.
	Branch string `json:"branch,omitempty"`
	// BuildType defaults to spec.BuildDockerfile when empty; must be one
	// of dockerfile, railpack, or static. build.type: image is rejected
	// (normalizeGitSourceBuildType): a connected git source redeploys on
	// every push, but an image-type service has no build step to redeploy
	// with, only a fixed, already-pushed reference that a new commit
	// can't change, so pinning one here would silently do nothing useful
	// on the next push.
	BuildType string `json:"build_type,omitempty"`
	BuildPath string `json:"build_path,omitempty"`
	// BaseDirectory is the build context relative to the repository root;
	// empty keeps the repository root. BuildPath stays relative to the root.
	BaseDirectory string `json:"base_directory,omitempty"`
	// BuildCommand and PublishDir build a static site before serving it
	// (build_type "static" only); see validateGitSourceStaticBuild.
	BuildCommand string `json:"build_command,omitempty"`
	PublishDir   string `json:"publish_dir,omitempty"`
	// StaticSPA serves index.html for unknown paths (build_type "static" only).
	// Omitted keeps the stored value on a reconnect.
	StaticSPA *bool `json:"static_spa,omitempty"`
	// Token is an optional git hosting personal access token for a
	// private repo, sent over HTTPS Basic auth as the password
	// (gitCheckoutWithToken, git_webhook.go). Empty on an update means
	// "leave the currently stored token, if any, unchanged"; there is no
	// way to explicitly clear a previously-set token short of
	// disconnecting and reconnecting the source (DELETE then PUT), the
	// same "known gap, left honest" shape handleDeleteBackupTarget's own
	// doc comment already accepts for secret deletion in this codebase:
	// internal/secrets.Manager has no delete operation today.
	Token string `json:"token,omitempty"`
	// AdditionalServices lets a push also rebuild sibling services under
	// the same app group (apps_group.go), keyed by the sibling
	// DesiredService's own name. Each sibling must already exist and
	// must not be name itself; see validateAdditionalServices. Rejected
	// together with Services (validateGitSourceServices): once a real
	// services: map is configured, a push fans out through that, and a
	// separate AdditionalServices list alongside it would just be an
	// ambiguous second fan-out for the same push.
	AdditionalServices map[string]store.GitSourceBuild `json:"additional_services,omitempty"`
	// Services is an app.yaml-style services: map (store.GitSource.Services's
	// own doc comment): once set, a push routes through the same
	// deploy.Pipeline.DeploySpec fan-out POST .../deploy-spec already
	// uses (handleGitPushWebhook), instead of the single-service Deploy
	// plus AdditionalServices walk. Validated the same way
	// handleDeploySpec validates its own services map
	// (validateDeploySpecServiceTypes).
	Services map[string]spec.Service `json:"services,omitempty"`
	// Databases is an app.yaml-style databases: map (store.GitSource.Databases's
	// own doc comment): validated the same way handleCreateDatabase
	// validates a database's engine (validateGitSourceDatabases), stored
	// so a pull request deploy can act on EphemeralInPreviews without
	// re-parsing app.yaml.
	Databases map[string]spec.Database `json:"databases,omitempty"`
	// TriggerMode picks which pushes trigger a deploy: spec.TriggerModePush
	// (default when empty) or spec.TriggerModeRelease, see
	// normalizeGitSourceTriggerMode.
	TriggerMode string `json:"trigger_mode,omitempty"`
	// ConnectionID attaches a saved git connection on the repository's own host.
	// Empty keeps the current one; instance admins only.
	ConnectionID string `json:"connection_id,omitempty"`
}

// validateGitSourceDatabases rejects a database key that doesn't match
// spec's own database-name pattern or an engine spec.Parse itself
// wouldn't accept: the same "validate against the real registry first"
// shape validateDatabaseResource (databases.go) already establishes,
// applied here because this map bypasses spec.Parse entirely (it never
// goes through app.yaml, only this JSON body).
func validateGitSourceDatabases(databases map[string]spec.Database) error {
	for name, d := range databases {
		if !gitSourceDatabaseNamePattern.MatchString(name) {
			return fmt.Errorf("databases[%q]: name must be lowercase alphanumeric and hyphens, starting with a letter", name)
		}
		switch d.Engine {
		case spec.EnginePostgres, spec.EngineRedis, spec.EngineMySQL, spec.EngineMongoDB, spec.EngineDocumentDB, spec.EngineDynamoDB, spec.EngineMariaDB, spec.EngineKeyDB, spec.EngineClickHouse, spec.EngineDragonfly, spec.EngineValkey,
			spec.EngineMeilisearch, spec.EngineQdrant, spec.EngineTypesense, spec.EngineMemcached, spec.EngineNATS, spec.EngineRabbitMQ:
		default:
			return fmt.Errorf("databases[%q]: engine %q is not supported", name, d.Engine)
		}
		if d.Engine == spec.EngineDynamoDB && !experimental.Enabled(experimental.DynamoDB) {
			return fmt.Errorf("databases[%q]: engine %q is not supported", name, d.Engine)
		}
	}
	return nil
}

// validateAdditionalServices rejects a self-reference (name fanning out
// to itself, which would double-deploy it) and any build_type this git
// source can't handle, then normalizes each entry's build_type the same
// way the primary service's own already does. It does not require each
// sibling to already exist as a store.App-linked service: an operator
// may reasonably connect the fan-out before the sibling's own first
// deploy, and handleGitPushWebhook already treats a missing sibling as a
// per-service failure at push time, not a connect-time error.
func validateAdditionalServices(name string, additional map[string]store.GitSourceBuild) (map[string]store.GitSourceBuild, error) {
	if len(additional) == 0 {
		return nil, nil
	}
	out := make(map[string]store.GitSourceBuild, len(additional))
	for svcName, build := range additional {
		if svcName == name {
			return nil, fmt.Errorf("additional_services: %q cannot list itself", svcName)
		}
		buildType, err := normalizeGitSourceBuildType(build.BuildType)
		if err != nil {
			return nil, fmt.Errorf("additional_services[%q]: %w", svcName, err)
		}
		out[svcName] = store.GitSourceBuild{BuildType: buildType, BuildPath: build.BuildPath}
	}
	return out, nil
}

// validateGitSourceBindMounts applies the same host path rules a direct deploy
// gets, since a push later deploys these services without another check.
func validateGitSourceBindMounts(services map[string]spec.Service) error {
	for _, svc := range services {
		for _, v := range svc.Volumes {
			if v.HostPath == "" {
				continue
			}
			if err := bindmount.ValidateHostPath(v.HostPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateGitSourceServices rejects services alongside a non-empty
// additional, since routing a push through both DeploySpec's fan-out and
// the AdditionalServices walk for the same push would double-deploy
// whatever service key happens to be named in both, and validates each
// service's own build.type the same way handleDeploySpec does
// (validateDeploySpecServiceTypes, apps_multi.go), so a persisted
// services: map can never contain a build.type internal/deploy.Pipeline
// can't handle either.
func validateGitSourceServices(services map[string]spec.Service, additional map[string]store.GitSourceBuild) error {
	if len(services) == 0 {
		return nil
	}
	if len(additional) > 0 {
		return errors.New("services and additional_services cannot both be set: a services map already fans out every service on push")
	}
	for key, svc := range services {
		// A malformed glob matches nothing, which would silently skip every push.
		if err := validateDeployPaths(gitDeploySettings{DeployPaths: svc.Build.WatchPaths, DeployPathsIgnore: svc.Build.WatchPathsIgnore}); err != nil {
			return fmt.Errorf("service %q watch paths: %w", key, err)
		}
	}
	return validateDeploySpecServiceTypes(services)
}

// normalizeGitSourceBuildType mirrors handleTriggerBuild's own build.type
// validation (builds.go) for the types a git source can meaningfully
// redeploy on every push: empty defaults to dockerfile, compose is
// rejected as not-yet-supported (internal/deploy.Pipeline.Deploy has no
// real case for it), image is rejected because a persistent git source
// has nothing to redeploy for it (see setGitSourceRequest.BuildType's own
// doc comment), anything else unrecognized is a 400. A separate copy
// rather than a shared helper: builds.go's version is embedded directly
// in that handler's larger validation flow, and the two request shapes
// differ (BuildType/BuildPath as top-level fields here, a nested Build
// sub-object there), the same "two fetchFuncs, one per caller"
// duplication builds.go's own gitCheckout doc comment already accepts
// for an analogous pair.
func normalizeGitSourceBuildType(buildType string) (string, error) {
	if buildType == "" {
		return spec.BuildDockerfile, nil
	}
	switch buildType {
	case spec.BuildDockerfile, spec.BuildRailpack, spec.BuildStatic:
		return buildType, nil
	case spec.BuildCompose:
		return "", fmt.Errorf("build_type %q is not supported for a git source: a compose file always declares its own set of services, which can only be expanded into a real multi-service deploy (POST /api/v1/apps/{name}/deploy-spec), never a single one this source's own webhook rebuilds", buildType)
	case spec.BuildImage:
		return "", fmt.Errorf("build_type %q is not supported for a git source: a pinned image has nothing to rebuild on push, use POST /api/v1/apps/{name}/deploys to redeploy it directly", buildType)
	default:
		return "", fmt.Errorf("build_type %q is not recognized", buildType)
	}
}

// normalizeGitSourceTriggerMode defaults empty to spec.TriggerModePush
// (every git source created before this field existed) and rejects
// anything but the two recognized modes.
func normalizeGitSourceTriggerMode(triggerMode string) (string, error) {
	if triggerMode == "" {
		return spec.TriggerModePush, nil
	}
	switch triggerMode {
	case spec.TriggerModePush, spec.TriggerModeRelease, spec.TriggerModeManual:
		return triggerMode, nil
	default:
		return "", fmt.Errorf("trigger_mode %q is not recognized", triggerMode)
	}
}

// effectiveGitSourceTriggerMode defaults an empty (pre-migration, or
// written by a caller that skipped normalizeGitSourceTriggerMode) trigger
// mode to spec.TriggerModePush, the same default
// normalizeGitSourceTriggerMode applies at write time. Used at read time
// (git_webhook.go's gating logic, toGitSourceResource) so a git source
// row from before this field existed behaves exactly as it always has.
func effectiveGitSourceTriggerMode(triggerMode string) string {
	if triggerMode == "" {
		return spec.TriggerModePush
	}
	return triggerMode
}

// useRepoAsSourceRequest is the request body every provider's own
// use-as-source handler decodes (GitHub, GitLab, Bitbucket): which app
// the picked repo becomes the connected git source for, plus the same
// optional build configuration handleSetGitSource's own request
// accepts. One shared type rather than a separate, structurally
// identical one per provider: the URL's own path parameters
// (owner/repo, project id, workspace/repoSlug) identify which repo,
// never this body, so the body shape has never actually differed.
type useRepoAsSourceRequest struct {
	AppName string `json:"app_name"`
	// Repo names the repository on a git provider connection: a project id for GitLab, owner/name otherwise.
	Repo      string `json:"repo,omitempty"`
	Branch    string `json:"branch,omitempty"`
	BuildType string `json:"build_type,omitempty"`
	BuildPath string `json:"build_path,omitempty"`
	// BaseDirectory is the build context, relative to the repository root.
	BaseDirectory string `json:"base_directory,omitempty"`
	TriggerMode   string `json:"trigger_mode,omitempty"`
}

// decodeUseAsSourceRequest is the common preamble every provider's own
// use-as-source handler needs before its own provider-specific repo
// lookup: decode the body, validate app_name and build_type/build_path,
// and confirm the target app exists. ok is false once this has already
// written an HTTP error response, in which case the caller must return
// immediately without writing anything else.
func (rt *Router) decodeUseAsSourceRequest(w http.ResponseWriter, r *http.Request, logPrefix string) (req useRepoAsSourceRequest, buildType, triggerMode string, ok bool) {
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return req, "", "", false
	}
	if req.AppName == "" {
		writeError(w, http.StatusBadRequest, "app_name is required")
		return req, "", "", false
	}
	buildType, err := normalizeGitSourceBuildType(req.BuildType)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return req, "", "", false
	}
	if buildType == "railpack" && req.BuildPath != "" {
		writeError(w, http.StatusBadRequest, "build_path is not meaningful for build_type \"railpack\"")
		return req, "", "", false
	}
	req.BaseDirectory, req.BuildPath, err = validateGitSourceBuildPaths(buildType, req.BaseDirectory, req.BuildPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return req, "", "", false
	}
	triggerMode, err = normalizeGitSourceTriggerMode(req.TriggerMode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return req, "", "", false
	}

	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "app not found"), appRef(req.AppName)) || !rt.authorizeAgentRefs(w, r, appRef(req.AppName)) {
		return req, "", "", false
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), req.AppName); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return req, "", "", false
	} else if err != nil {
		rt.internalError(w, logPrefix+": load app failed", err, slog.String("app_name", req.AppName))
		return req, "", "", false
	}
	if rt.refuseBindMountApps(w, r, req.AppName) {
		return req, "", "", false
	}

	return req, buildType, triggerMode, true
}

// requireHTTPOrHTTPSScheme rejects any repoURL scheme go-git's client
// registry would otherwise happily dial (notably "file", see
// build.ValidatePublicRepoURL's own doc comment): a connected git source
// is control-plane-initiated I/O the same way listRemoteBranches's own
// repoURL already is, so it gets the identical restriction.
func requireHTTPOrHTTPSScheme(repoURL string) error {
	return build.ValidatePublicRepoURL(repoURL)
}

// randomWebhookSecret generates a 256-bit HMAC key, URL-safe base64
// encoded (44 characters): sized for HMAC-SHA256, the same algorithm
// internal/webhook.VerifySignature (and this package's own
// handleGitPushWebhook) verifies incoming pushes against.
func randomWebhookSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate webhook secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// gitSourceSummaryResource is GET /api/v1/apps/git-sources' per-row shape:
// just enough for a repo picker to flag "this repo is already deployed as
// app X", never the full connect-flow detail handleGetGitSource returns.
type gitSourceSummaryResource struct {
	ServiceName string `json:"service_name"`
	RepoURL     string `json:"repo_url"`
	Branch      string `json:"branch"`
}

// handleListGitSources handles GET /api/v1/apps/git-sources: not scoped
// to one app, so it filters with callerAppVisibility the same way
// handleListApps/handleAppsSummary do, rather than requireAbilityForResource.
func (rt *Router) handleListGitSources(w http.ResponseWriter, r *http.Request) {
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: list git sources: resolve caller failed", err)
		return
	}
	sources, err := rt.gitSources.ListGitSources(r.Context())
	if err != nil {
		rt.internalError(w, "api: list git sources failed", err)
		return
	}
	out := make([]gitSourceSummaryResource, 0, len(sources))
	for _, s := range sources {
		if filtered && !canRead(s.ServiceName) {
			continue
		}
		out = append(out, gitSourceSummaryResource{ServiceName: s.ServiceName, RepoURL: maskRepoURL(s.RepoURL), Branch: s.Branch})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetGitSource handles GET /api/v1/apps/{name}/git-source.
func (rt *Router) handleGetGitSource(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	gs, err := rt.gitSources.GetGitSource(r.Context(), name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get git source failed", err, slog.String("name", name))
		return
	}

	var hasToken bool
	if rt.gitSourceSecrets != nil {
		hasToken, err = rt.gitSourceSecrets.Exists(r.Context(), store.GitSourceSecretsKey(name), gitSourceTokenKey)
		if err != nil {
			rt.internalError(w, "api: get git source: check token failed", err, slog.String("name", name))
			return
		}
	}

	writeJSON(w, http.StatusOK, rt.gitSourceResourceFor(withRequestOrigin(r.Context(), r), *gs, hasToken, name))
}

// handleSetGitSource handles PUT /api/v1/apps/{name}/git-source: connect
// a repo (creating a new webhook secret) the first time it's called for
// an app, or edit the connection (repo_url/branch/build config, and
// optionally rotate the deploy token) on every call after. The webhook
// secret itself is never regenerated by an update: GitHub's own
// already-configured webhook still needs to keep matching the value this
// handler returned the one time it was generated, so silently rotating
// it on an unrelated field edit would break a working webhook out from
// under the operator. Response body: WebhookSecret is only ever
// populated on the create path (see gitSourceResource's own doc comment
// for why that's a deliberate, one-time exception to this package's
// general "never decrypt a secret back into a response" rule, the same
// rule handleSetSecret's own doc comment establishes for app env
// secrets).
func (rt *Router) handleSetGitSource(w http.ResponseWriter, r *http.Request) {
	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "git sources are not configured on this control plane (no master key set)")
		return
	}

	name := r.PathValue("name")

	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set git source: load app failed", err, slog.String("name", name))
		return
	}

	req, sent, err := decodeSetGitSource(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if r.URL.Query().Get(queryKeepUnset) == "true" {
		if err := rt.keepUnsetGitSource(r.Context(), name, &req, sent); err != nil {
			rt.internalError(w, "api: set git source failed", err, slog.String("name", name))
			return
		}
	}
	if req.RepoURL == "" {
		writeError(w, http.StatusBadRequest, "repo_url is required")
		return
	}
	if req.RepoURL, err = rt.unmaskRepoURL(r.Context(), name, req.RepoURL); err != nil {
		rt.internalError(w, "api: set git source failed", err, slog.String("name", name))
		return
	}
	if err := requireHTTPOrHTTPSScheme(req.RepoURL); err != nil && !gitsshkey.IsSSHURL(req.RepoURL) {
		writeError(w, http.StatusBadRequest, "repo_url must use http, https or ssh")
		return
	}
	if pipeline.CleartextCredential(req.RepoURL) {
		held, err := rt.sendsGitCredential(r.Context(), name, req)
		if err != nil {
			rt.internalError(w, "api: set git source: check credential failed", err, slog.String("name", name))
			return
		}
		if held {
			writeError(w, http.StatusBadRequest, "repo_url must use https when a token or connection is attached (or set "+pipeline.AllowHTTPAuthEnv+"=true on the control plane)")
			return
		}
	}
	if msg := invalidBranchMessage(req.Branch); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	buildType, err := normalizeGitSourceBuildType(req.BuildType)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if buildType == spec.BuildRailpack && req.BuildPath != "" {
		writeError(w, http.StatusBadRequest, "build_path is not meaningful for build_type \"railpack\"")
		return
	}
	baseDirectory, buildPath, err := validateGitSourceBuildPaths(buildType, req.BaseDirectory, req.BuildPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateGitSourceStaticBuild(name, buildType, buildPath, req.BuildCommand, req.PublishDir); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	additionalServices, err := validateAdditionalServices(name, req.AdditionalServices)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateGitSourceServices(req.Services, additionalServices); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rt.refuseBindMountApps(w, r, gitSourceApps(name, additionalServices)...) {
		return
	}
	rootCaller := rt.callerHasAbility(r, AbilityRoot)
	if deploySpecHasBindMount(req.Services) {
		if !rootCaller {
			writeError(w, http.StatusForbidden, "one or more services declare a bind mount, which requires the root ability")
			return
		}
		if err := validateGitSourceBindMounts(req.Services); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if !rt.authorizeSpecDatabaseRefs(w, r, name, req.Services) {
		return
	}
	if !rt.authorizeServiceNames(w, r, name, specServiceNames(name, "", req.Services)) {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusBadRequest, ""), appRefs(slices.Collect(maps.Keys(additionalServices)))...) {
		return
	}
	if !rt.authorizeAgentAdditionalServices(w, r, name, slices.Collect(maps.Keys(additionalServices))) {
		return
	}
	// The stored services map is deployed later with no caller check, so credentials are checked now.
	var held []store.DesiredService
	for _, n := range specServiceNames(name, "", req.Services) {
		if svc, gerr := rt.apps.GetDesiredService(r.Context(), n); gerr == nil {
			held = append(held, *svc)
		}
	}
	if !rt.authorizeSpecRegistryCredentials(w, r, req.Services, held) {
		return
	}
	if err := validateGitSourceDatabases(req.Databases); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, databasesSent := sent["databases"]
	seedGrants, ok := rt.authorizeGitSourceSeeds(w, r, name, req.Databases, databasesSent)
	if !ok {
		return
	}
	triggerMode, err := normalizeGitSourceTriggerMode(req.TriggerMode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if !rt.authorizeSourceConnection(w, r, req.ConnectionID, req.RepoURL) {
		return
	}

	branch := req.Branch
	if branch == "" {
		branch = rt.defaultGitSourceBranch(r.Context(), name, req.RepoURL, req.Token)
	}
	result, err := rt.connectGitSource(withRequestOrigin(r.Context(), r), name, connectGitSourceParams{
		ConnectionID: req.ConnectionID,
		RepoURL:      req.RepoURL, Branch: branch, BuildType: buildType, BuildPath: buildPath, BaseDirectory: baseDirectory, BuildCommand: req.BuildCommand, PublishDir: req.PublishDir, StaticSPA: req.StaticSPA, Token: req.Token,
		AdditionalServices: additionalServices, Services: req.Services, Databases: req.Databases,
		TriggerMode: triggerMode, RootCaller: rootCaller,
	})
	if errors.Is(err, errGitSourceKindConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, errGitSourceSecretSave) || errors.Is(err, errGitSourceConnectionAttach) {
		rt.logger.Error("api: set git source failed", slog.String("error", err.Error()), slog.String("name", name))
		msg := "the git source was not connected because its credentials could not be stored securely. Check the control plane master key and secret storage, then save again."
		if errors.Is(err, errGitSourceConnectionAttach) {
			msg = "the git source was saved, but the git connection could not be attached. Save again, then rotate the webhook secret if this was the first connect."
		}
		rt.partialFailure(w, msg)
		return
	}
	if err != nil {
		rt.internalError(w, "api: set git source failed", err, slog.String("name", name))
		return
	}
	if err := rt.recordSeedGrants(r, name, seedGrants); err != nil {
		rt.logger.Error("api: set git source: record seed access failed", slog.String("error", err.Error()), slog.String("name", name))
		rt.partialFailure(w, "the git source was saved, but database seed access could not be recorded. Save again to retry.")
		return
	}

	status := http.StatusOK
	if result.Creating {
		status = http.StatusCreated
	}
	rt.logger.Info("api: git source connected", slog.String("name", name), slog.String("repo_url", redactURLCredentials(req.RepoURL)), slog.Bool("creating", result.Creating))
	writeJSON(w, status, result.Resource)
}

// defaultGitSourceBranch is the repository's default branch, or webhook.DefaultBranch when it cannot be read.
// Only the request's own token is sent: a stored one must not follow a changed URL.
func (rt *Router) defaultGitSourceBranch(ctx context.Context, name, repoURL, token string) string {
	ctx, cancel := context.WithTimeout(ctx, gitAccessTimeout)
	defer cancel()
	refs, err := rt.remoteRefs(rt.gitAuthCtx(ctx, name, repoURL), repoURL, token)
	if err != nil {
		rt.logger.Warn("api: set git source: default branch lookup failed", slog.String("name", name), slog.String("error", redactURLCredentials(err.Error())))
		return webhook.DefaultBranch
	}
	if refs.Default == "" {
		return webhook.DefaultBranch
	}
	return refs.Default
}

// sendsGitCredential reports whether saving req leaves a token to be sent to its repository.
func (rt *Router) sendsGitCredential(ctx context.Context, name string, req setGitSourceRequest) (bool, error) {
	if req.Token != "" || req.ConnectionID != "" {
		return true, nil
	}
	prev, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load existing git source: %w", err)
	}
	if !sameRepoURL(prev.RepoURL, req.RepoURL) {
		return false, nil
	}
	return rt.gitSourceSecrets.Exists(ctx, store.GitSourceSecretsKey(name), gitSourceTokenKey)
}

var (
	errGitSourceSecretSave       = errors.New("store git credentials")
	errGitSourceConnectionAttach = errors.New("attach git connection")
)

// connectGitSourceParams is connectGitSource's already-validated input:
// every field a caller derives its own way (a hand-typed form for
// handleSetGitSource, a picked GitLab project for
// handleUseGitLabProjectAsSource) before reaching this shared step.
type connectGitSourceParams struct {
	RepoURL   string
	Branch    string
	BuildType string
	BuildPath string
	// BaseDirectory is the already-validated build context directory.
	BaseDirectory string
	BuildCommand  string
	PublishDir    string
	// StaticSPA nil keeps the stored value on an update.
	StaticSPA *bool
	// KeepStaticBuild also keeps the stored build command and publish dir
	// for callers that never carry them (repo pickers).
	KeepStaticBuild bool
	// Token is optional; empty means "leave whatever is currently
	// stored unchanged" on an update, matching setGitSourceRequest's own
	// Token field.
	Token              string
	AdditionalServices map[string]store.GitSourceBuild
	Services           map[string]spec.Service
	Databases          map[string]spec.Database
	// TriggerMode is always already-normalized (normalizeGitSourceTriggerMode)
	// by the time a caller builds this struct.
	TriggerMode string
	// ComposePath marks a compose app source; empty for a single-service one.
	ComposePath string
	// RootCaller is set only by the manual connect handler when the caller holds the root ability.
	RootCaller bool
	// ConnectionID is an already-authorized connection to attach; empty keeps the current one.
	ConnectionID string
}

// connectGitSourceResult is connectGitSource's return: the resource to
// send back (WebhookSecret populated only when Creating is true) plus
// whether this call created a new git source or updated an existing one,
// so each caller can pick its own HTTP status for that distinction.
type connectGitSourceResult struct {
	Resource gitSourceResource
	Creating bool
}

// connectGitSource is the one place a repository actually becomes an
// app's connected git source: generates a webhook secret on first
// connect, stores the optional deploy token, and persists the
// store.GitSource row. handleSetGitSource (the manual connect form) and
// handleUseGitLabProjectAsSource (GitLab's "use project as source"
// action) both call this rather than each reimplementing the connect
// logic, so a GitLab-originated source ends up in exactly the same
// store.GitSource shape, behind the exact same webhook receiver, as a
// hand-typed one.
func (rt *Router) connectGitSource(ctx context.Context, name string, p connectGitSourceParams) (connectGitSourceResult, error) {
	key := store.GitSourceSecretsKey(name)

	prev, err := rt.gitSources.GetGitSource(ctx, name)
	creating := errors.Is(err, store.ErrGitSourceNotFound)
	if err != nil && !creating {
		return connectGitSourceResult{}, fmt.Errorf("load existing git source: %w", err)
	}
	staticSPA := p.StaticSPA != nil && *p.StaticSPA
	if p.StaticSPA == nil && !creating && prev != nil {
		staticSPA = prev.StaticSPA
	}
	staticSPA = staticSPA && p.BuildType == spec.BuildStatic
	if !creating && prev != nil && (prev.ComposePath != "") != (p.ComposePath != "") {
		return connectGitSourceResult{}, errGitSourceKindConflict
	}
	if p.KeepStaticBuild && !creating && prev != nil && p.BuildType == spec.BuildStatic {
		if p.BuildCommand == "" {
			p.BuildCommand = prev.BuildCommand
		}
		if p.PublishDir == "" {
			p.PublishDir = prev.PublishDir
		}
	}

	var webhookSecretPlain string
	if creating {
		webhookSecretPlain, err = randomWebhookSecret()
		if err != nil {
			return connectGitSourceResult{}, fmt.Errorf("generate webhook secret: %w", err)
		}
		if err := rt.gitSourceSecrets.SetValue(ctx, key, gitSourceSecretKey, webhookSecretPlain); err != nil {
			return connectGitSourceResult{}, fmt.Errorf("%w: save webhook secret: %w", errGitSourceSecretSave, err)
		}
	}
	if p.Token != "" {
		if err := rt.gitSourceSecrets.SetValue(ctx, key, gitSourceTokenKey, p.Token); err != nil {
			return connectGitSourceResult{}, fmt.Errorf("%w: save deploy token: %w", errGitSourceSecretSave, err)
		}
	}

	triggerMode := p.TriggerMode
	if triggerMode == "" {
		triggerMode = spec.TriggerModePush
	}
	// A new repository host must never receive the credential saved for the old one.
	if !creating && prev != nil && p.Token == "" && !sameRepoURL(prev.RepoURL, p.RepoURL) {
		del, ok := rt.gitSourceSecrets.(sshKeyDeleter)
		if !ok {
			return connectGitSourceResult{}, errors.New("clear saved git credentials: secret store cannot delete values")
		}
		for _, k := range []string{gitSourceTokenKey, gitSSHHostKey} {
			if err := del.DeleteValue(ctx, key, k); err != nil {
				return connectGitSourceResult{}, fmt.Errorf("clear saved git credentials: %w", err)
			}
		}
	}
	// A team scoped repoint must not carry the connection's credential to another repository.
	if !creating && prev != nil && prev.ConnectionID != "" && rt.gitConns != nil && !gitHubAppTokenAllowed(ctx) && !sameRepoURL(prev.RepoURL, p.RepoURL) {
		if err := rt.gitConns.SetGitSourceConnection(ctx, name, ""); err != nil {
			return connectGitSourceResult{}, fmt.Errorf("clear git source connection: %w", err)
		}
	}
	// Approval comes from a root save of the bind mounts, or survives only an untouched services map and repo.
	approved := deploySpecHasBindMount(p.Services) && (p.RootCaller ||
		(!creating && prev != nil && prev.BindMountsApproved && sameRepoURL(prev.RepoURL, p.RepoURL) && reflect.DeepEqual(prev.Services, p.Services)))
	if err := rt.gitSources.SaveGitSourceWithAppAuth(ctx, store.GitSource{
		ServiceName: name, RepoURL: p.RepoURL, Branch: p.Branch, BuildType: p.BuildType, BuildPath: p.BuildPath, BaseDirectory: p.BaseDirectory, BuildCommand: p.BuildCommand, PublishDir: p.PublishDir, StaticSPA: staticSPA,
		AdditionalServices: p.AdditionalServices, Services: p.Services, Databases: p.Databases,
		TriggerMode: triggerMode, ComposePath: p.ComposePath, BindMountsApproved: approved,
	}, gitHubAppTokenAllowed(ctx)); err != nil {
		return connectGitSourceResult{}, fmt.Errorf("save git source: %w", err)
	}
	if p.ConnectionID != "" {
		if err := rt.gitConns.SetGitSourceConnection(ctx, name, p.ConnectionID); err != nil {
			return connectGitSourceResult{}, fmt.Errorf("%w: %w", errGitSourceConnectionAttach, err)
		}
	}

	saved, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		return connectGitSourceResult{}, fmt.Errorf("reload git source: %w", err)
	}
	hasToken, err := rt.gitSourceSecrets.Exists(ctx, key, gitSourceTokenKey)
	if err != nil {
		return connectGitSourceResult{}, fmt.Errorf("check deploy token: %w", err)
	}

	resource := rt.gitSourceResourceFor(ctx, *saved, hasToken, name)
	if creating {
		resource.WebhookSecret = webhookSecretPlain
	}
	return connectGitSourceResult{Resource: resource, Creating: creating}, nil
}

// rotateGitSourceWebhookSecretRequest is the optional body of the rotate route.
type rotateGitSourceWebhookSecretRequest struct {
	// RevokeOld drops any previous secret at once instead of keeping it for the grace window.
	RevokeOld bool `json:"revoke_old,omitempty"`
}

var gitSourceRotateLocks sync.Map

func lockGitSourceRotate(name string) func() {
	v, _ := gitSourceRotateLocks.LoadOrStore(name, &sync.Mutex{})
	mu, _ := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// handleRotateGitSourceWebhookSecret handles POST
// /api/v1/apps/{name}/git-source/rotate-webhook-secret: mints a fresh
// secret without touching repo_url/branch/build config, the narrow
// alternative to DELETE-then-PUT. WebhookSecret is populated once, same
// as handleSetGitSource's create path; the old secret keeps verifying
// until security.webhook_secret_grace ends (never when that is 0).
func (rt *Router) handleRotateGitSourceWebhookSecret(w http.ResponseWriter, r *http.Request) {
	w, auditDone := rt.auditRotationScope(w, r, auditActionGitWebhookRotate, r.PathValue("name"))
	defer auditDone()
	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "git sources are not configured on this control plane (no master key set)")
		return
	}

	name := r.PathValue("name")

	req, ok := decodeJSON[rotateGitSourceWebhookSecretRequest](w, r, 4096, decodeAllowEmpty(), decodeSingle())
	if !ok {
		return
	}

	// Serializes concurrent rotations so one cannot stage the other's already replaced secret.
	defer lockGitSourceRotate(name)()

	gs, err := rt.gitSources.GetGitSource(r.Context(), name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: rotate git source webhook secret: load git source failed", err, slog.String("name", name))
		return
	}

	newSecret, err := randomWebhookSecret()
	if err != nil {
		rt.internalError(w, "api: rotate git source webhook secret: generate secret failed", err, slog.String("name", name))
		return
	}

	key := store.GitSourceSecretsKey(name)
	// A missing current secret just means nothing to keep during the grace window.
	oldSecret, _ := rt.gitSourceSecrets.Resolve(r.Context(), key, gitSourceSecretKey)
	if req.RevokeOld {
		oldSecret = ""
	}
	graceUntil, err := rt.stageOldWebhookSecret(r.Context(), name, oldSecret)
	if err != nil {
		rt.internalError(w, "api: rotate git source webhook secret: keep old secret failed", err, slog.String("name", name))
		return
	}
	if err := rt.gitSourceSecrets.SetValue(r.Context(), key, gitSourceSecretKey, newSecret); err != nil {
		rt.clearOldWebhookSecret(r.Context(), name)
		rt.internalError(w, "api: rotate git source webhook secret: save secret failed", err, slog.String("name", name))
		return
	}

	hasToken, err := rt.gitSourceSecrets.Exists(r.Context(), key, gitSourceTokenKey)
	if err != nil {
		rt.internalError(w, "api: rotate git source webhook secret: check deploy token failed", err, slog.String("name", name))
		return
	}

	resource := rt.gitSourceResourceFor(withRequestOrigin(r.Context(), r), *gs, hasToken, name)
	resource.WebhookSecret = newSecret
	resource.WebhookSecretGraceUntil = formatGraceUntil(graceUntil)

	rt.logger.Info("api: git source webhook secret rotated", slog.String("name", name), slog.Bool("grace", !graceUntil.IsZero()))
	writeJSON(w, http.StatusOK, resource)
}

// handleDeleteGitSource handles DELETE /api/v1/apps/{name}/git-source.
// The deploy token and webhook secret are erased with the row so a later
// connect starts clean.
//
// With ?remove_webhook=true the webhook this control plane added is removed at the git host too, and
// the answer is 200 with the outcome in "cleanup". A webhook added by hand always stays.
func (rt *Router) handleDeleteGitSource(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var cleanup *appCleanup
	if r.URL.Query().Get("remove_webhook") == "true" {
		// Read first: the row and its secrets hold the only record of the hook.
		cleanup = rt.prepareAppCleanup(r, store.DesiredService{Name: name}, []string{removalWebhook})
	}

	// Without the repository, a push reads the usual file names again, which can be another compose file.
	if rt.connectedComposePath(r.Context(), name) != "" {
		if err := rt.noteComposePathChange(r, name); err != nil {
			rt.internalError(w, "api: delete git source: record path change failed", err, slog.String("name", name))
			return
		}
	}
	err := rt.gitSources.DeleteGitSource(r.Context(), name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete git source failed", err, slog.String("name", name))
		return
	}
	rt.eraseGitSourceSecrets(r.Context(), name)
	rt.revokePagesHookOnDisconnect(r, name)

	if cleanup != nil {
		results := rt.runAppCleanups(r, cleanup)
		if results == nil {
			results = []removalResult{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "disconnected", "cleanup": results})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// authorizeAgentAdditionalServices applies the agent limits to sibling apps the source does not list yet.
func (rt *Router) authorizeAgentAdditionalServices(w http.ResponseWriter, r *http.Request, name string, apps []string) bool {
	if len(apps) == 0 {
		return true
	}
	prev, err := rt.gitSources.GetGitSource(r.Context(), name)
	if err != nil && !errors.Is(err, store.ErrGitSourceNotFound) {
		rt.internalError(w, "api: git source: load for agent limits", err)
		return false
	}
	if prev != nil {
		apps = slices.DeleteFunc(apps, func(a string) bool {
			_, held := prev.AdditionalServices[a]
			return held
		})
	}
	return rt.authorizeAgentRefs(w, r, appRefs(apps)...)
}
