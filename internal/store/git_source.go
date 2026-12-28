package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/glincker/levelrail/internal/spec"
)

// GitSource is one app's connected git repository (migrations/0029_service_git_sources.sql):
// what internal/webhook.Config held as static, single-app, server-only
// configuration, now persisted per app so a control plane can auto-deploy
// more than one app from a git push. RepoURL/Branch/BuildType/BuildPath
// are everything internal/api needs to rebuild a spec.Service the same
// way handleTriggerBuild's specServiceFromDesired already does for a
// manual build trigger; the deploy token (private repo auth) and webhook
// HMAC secret are deliberately not fields here, see GitSourceSecretsKey's
// own doc comment for where they actually live.
type GitSource struct {
	ServiceName string
	RepoURL     string
	Branch      string
	BuildType   string
	// BuildPath is the Dockerfile (or static output directory), relative to
	// the repository root.
	BuildPath string
	// BaseDirectory is the build context, relative to the repository root.
	// Empty means the repository root.
	BaseDirectory string
	// BuildCommand and PublishDir turn a static source into a built site:
	// the command runs in a build container and PublishDir (relative to
	// BaseDirectory) is what gets served. Both empty serves BuildPath as-is.
	BuildCommand string
	PublishDir   string
	// StaticSPA serves index.html for unknown paths of a static source.
	StaticSPA bool
	// BuildArgs and BuildSecrets apply to every build of this source. Only secret names are kept.
	BuildArgs    map[string]string
	BuildSecrets []string
	// AdditionalServices lets one push fan out to sibling services under
	// the same store.App (apps_group.go): keyed by the sibling
	// DesiredService's own name, each entry carries just enough to call
	// specServiceFromDesired for it (migrations/0057_git_source_additional_services.sql).
	// A monorepo's other services rarely share this app's exact build
	// config, so this is a map, not a single shared BuildType/BuildPath.
	//
	// Mutually exclusive with Services (internal/api's
	// validateAdditionalServices enforces this at write time): an app
	// that has grown a real Services map fans out through that instead,
	// see Services's own doc comment.
	AdditionalServices map[string]GitSourceBuild
	// Services is an app.yaml-style services: map, persisted so a push
	// can re-run the same fan-out deploy.Pipeline.DeploySpec (internal/
	// api/apps_multi.go's handleDeploySpec) already performs for a
	// manual/API-triggered multi-service deploy, without an operator
	// re-submitting it by hand on every commit
	// (migrations/0063_git_source_services_spec.sql). Empty/nil for
	// every git source created before this field existed, and for any
	// git source that only ever used AdditionalServices: a webhook keeps
	// walking AdditionalServices exactly as before when this is empty,
	// see handleGitPushWebhook's own doc comment.
	Services map[string]spec.Service
	// BindMountsApproved is true only when a root caller saved Services with
	// host bind mounts; pushes may then deploy them. Never carried by a copy.
	BindMountsApproved bool
	// Databases is an app.yaml-style databases: map, persisted the same
	// way and for the same reason Services is (migrations/
	// 0091_git_source_databases_spec.sql): a pull request webhook needs
	// to see which databases the app declares, in particular which ones
	// set ephemeralInPreviews, without re-fetching and parsing app.yaml
	// on every push. Independent of Services/AdditionalServices: a
	// single-service preview (no Services map at all) can still declare
	// databases.
	Databases map[string]spec.Database
	// TriggerMode picks which pushes actually deploy
	// (migrations/0106_git_source_trigger_mode.sql): spec.TriggerModePush
	// (the default, empty-string-safe zero value predating this field)
	// deploys on every push to Branch; spec.TriggerModeRelease deploys
	// only on a tag ref push or a GitHub "release" event, see
	// internal/api/git_webhook.go's gating logic.
	TriggerMode string
	// PreviewEnabled opts an app into preview environments per pull
	// request (migrations/0064_preview_environments.sql): off by
	// default, like every other opt-in feature toggle in this codebase.
	// Set only via SetGitSourcePreviewEnabled, the same "SaveGitSource
	// never writes it" shape AppID/ProjectID's own doc comments already
	// establish for a value that must never move silently on an
	// unrelated connect-form edit.
	PreviewEnabled bool
	// PostPRComments opts an app's preview environments into posting a
	// GitHub PR comment (the live preview URL, or a teardown notice) and
	// a commit status (pending/success/failure) on the pull request's
	// head commit (migrations/0081_git_source_pr_status.sql). Off by
	// default; only meaningful once PreviewEnabled is also on, but kept
	// as its own field rather than folded into PreviewEnabled: an
	// operator may want previews without the GitHub-visible noise, or
	// vice versa want the notifications wired up before flipping previews
	// on. Set only via SetGitSourcePostPRComments, the same
	// "SaveGitSource never writes it" shape PreviewEnabled's own doc
	// comment already establishes.
	PostPRComments bool
	// PRCommentCommands lets write-access commenters run /levelrail commands
	// on pull requests (migrations/2990). Off by default; set only through
	// SetGitSourcePRCommentCommands, never by SaveGitSource.
	PRCommentCommands bool
	// PRCommentCommandsForks additionally accepts commands on pull requests
	// whose head is a fork. Off by default.
	PRCommentCommandsForks bool
	// DeployPaths and DeployPathsIgnore filter which pushes deploy by the
	// files they changed (doublestar globs). Empty means every push
	// deploys. ReportStatus posts deploy and preview state back to the
	// forge; it defaults on. All three are set only via
	// SetGitSourceDeploySettings.
	DeployPaths       []string
	DeployPathsIgnore []string
	ReportStatus      bool
	// WaitForCI holds a push deploy until the commit's CI checks pass.
	// CIRequiredChecks names the checks to wait for; empty means all of
	// them. Both are set only via SetGitSourceCIGate.
	WaitForCI        bool
	CIRequiredChecks []string
	// TagPattern and BranchPattern narrow which pushed refs deploy (newline
	// separated globs, spec.MatchRefPatterns). Empty keeps the mode's match.
	// Set only via SetGitSourceTriggerPatterns.
	TagPattern    string
	BranchPattern string
	// ConnectionID is the git_provider_connections row the repository was
	// picked from; empty for a pasted URL or a GitHub source. Set only via
	// SetGitSourceConnection.
	ConnectionID string
	// AppAuth lets non-request flows (webhooks, poller, pipelines, previews)
	// clone this source with the GitHub App. False when a team scoped caller
	// set the source. Set only via SetGitSourceAppAuth.
	AppAuth bool
	// FetchSubmodules and FetchLFS make builds fetch submodules and LFS
	// objects. Off by default; set only via SetGitSourceFetchExtras.
	FetchSubmodules bool
	FetchLFS        bool
	// DependencyFilter skips pushes that touch nothing the app depends on.
	// Set only via SetGitSourceDependencyFilter.
	DependencyFilter bool
	// ComposePath is the repo-relative compose file of a compose app source;
	// empty for a single-service source. The two kinds never share a row.
	ComposePath string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// GitSourceBuild is one additional service's own build config within
// GitSource.AdditionalServices, mirroring this same struct's
// BuildType/BuildPath fields but scoped to a single sibling.
type GitSourceBuild struct {
	BuildType string `json:"build_type"`
	BuildPath string `json:"build_path,omitempty"`
}

// ErrGitSourceNotFound is returned by GetGitSource and DeleteGitSource
// when no git source is connected for a given service name.
var ErrGitSourceNotFound = errors.New("store: git source not found")

// GitSourceSecretsKey is the internal/secrets serviceName a git source's
// deploy token ("deploy_token" envKey) and webhook HMAC secret
// ("webhook_secret" envKey) are stored under, the same
// distinct-namespace-from-the-real-service reasoning
// BackupTargetSecretsKey's own doc comment already establishes: a git
// source's own credentials must never share a DEK with the app's actual
// runtime env secrets (service.go's SaveDesiredService/secret_env),
// which live under the plain service name.
func GitSourceSecretsKey(serviceName string) string {
	return "git-source/" + serviceName
}

// SaveGitSource creates a service's git source, or fully replaces it if
// one already exists: unlike SaveBackupTarget/SaveProject (insert-only,
// no legitimate "same id, different contents" case), PUT
// /api/v1/apps/{name}/git-source (internal/api) is a real
// connect-or-edit-the-connection endpoint, so this is an upsert, the
// same shape SaveSecretValue already uses for rotating a secret's value.
// created_at is left untouched by the ON CONFLICT branch, so it reflects
// when the source was first connected even across later edits.
func (db *DB) SaveGitSource(ctx context.Context, g GitSource) error {
	return db.saveGitSource(ctx, g, nil)
}

// SaveGitSourceWithAppAuth upserts the source and its app_auth flag in one
// statement, so a stop between two writes cannot leave a wider grant.
func (db *DB) SaveGitSourceWithAppAuth(ctx context.Context, g GitSource, appAuth bool) error {
	return db.saveGitSource(ctx, g, &appAuth)
}

// saveGitSource leaves app_auth untouched on update when appAuth is nil.
func (db *DB) saveGitSource(ctx context.Context, g GitSource, appAuth *bool) error {
	var authArg any
	if appAuth != nil {
		authArg = *appAuth
	}
	additionalJSON, err := marshalGitSourceAdditionalServices(g.AdditionalServices)
	if err != nil {
		return fmt.Errorf("store: save git source for %q: %w", g.ServiceName, err)
	}
	servicesJSON, err := marshalGitSourceServices(g.Services)
	if err != nil {
		return fmt.Errorf("store: save git source for %q: %w", g.ServiceName, err)
	}
	databasesJSON, err := marshalGitSourceDatabases(g.Databases)
	if err != nil {
		return fmt.Errorf("store: save git source for %q: %w", g.ServiceName, err)
	}
	staticSPAInt := 0
	if g.StaticSPA {
		staticSPAInt = 1
	}
	triggerMode := g.TriggerMode
	if triggerMode == "" {
		triggerMode = spec.TriggerModePush
	}
	bindApproved := 0
	if g.BindMountsApproved {
		bindApproved = 1
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO service_git_sources (service_name, repo_url, branch, build_type, build_path, base_directory, build_command, publish_dir, static_spa, additional_services, services_spec, databases_spec, trigger_mode, app_auth, compose_path, bind_mounts_approved, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, 1), ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		ON CONFLICT (service_name) DO UPDATE SET
			repo_url = excluded.repo_url,
			branch = excluded.branch,
			build_type = excluded.build_type,
			build_path = excluded.build_path,
			base_directory = excluded.base_directory,
			build_command = excluded.build_command,
			publish_dir = excluded.publish_dir,
			static_spa = excluded.static_spa,
			additional_services = excluded.additional_services,
			services_spec = excluded.services_spec,
			databases_spec = excluded.databases_spec,
			trigger_mode = excluded.trigger_mode,
			compose_path = excluded.compose_path,
			bind_mounts_approved = excluded.bind_mounts_approved,
			app_auth = COALESCE(?, service_git_sources.app_auth),
			updated_at = excluded.updated_at
	`, g.ServiceName, g.RepoURL, g.Branch, g.BuildType, g.BuildPath, g.BaseDirectory, g.BuildCommand, g.PublishDir, staticSPAInt, additionalJSON, servicesJSON, databasesJSON, triggerMode, authArg, g.ComposePath, bindApproved, authArg)
	if err != nil {
		return fmt.Errorf("store: save git source for %q: %w", g.ServiceName, err)
	}
	return nil
}

const selectGitSource = `
		SELECT service_name, repo_url, branch, build_type, build_path, base_directory, build_command, publish_dir, static_spa, additional_services, services_spec, databases_spec, trigger_mode, preview_enabled, post_pr_comments, pr_comment_commands, pr_comment_commands_forks, deploy_paths, deploy_paths_ignore, report_status, created_at, updated_at, connection_id, wait_for_ci, ci_required_checks, app_auth, trigger_tag_pattern, trigger_branch_pattern, fetch_submodules, fetch_lfs, compose_path, dependency_filter, bind_mounts_approved
		FROM service_git_sources WHERE service_name = ?
	`

// GetGitSource returns the git source connected to serviceName, or
// ErrGitSourceNotFound if none is.
func (db *DB) GetGitSource(ctx context.Context, serviceName string) (*GitSource, error) {
	row := db.reader().QueryRowContext(ctx, selectGitSource, serviceName)
	g, err := scanGitSource(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGitSourceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get git source for %q: %w", serviceName, err)
	}
	if err := db.loadBuildInputs(ctx, g); err != nil {
		return nil, err
	}
	return g, nil
}

// GitSourceSummary is the trimmed-down row ListGitSources returns: just
// enough for a caller to map a repo back to the app deploying it, without
// paying for every JSON column GetGitSource scans.
type GitSourceSummary struct {
	ServiceName string
	RepoURL     string
	Branch      string
}

// ListGitSources returns every connected git source's service name, repo
// URL and branch, for callers that need to map a repo back to the app
// deploying it (e.g. a "this repo is already in use" check) without
// fetching each one's full GitSource individually.
func (db *DB) ListGitSources(ctx context.Context) ([]GitSourceSummary, error) {
	rows, err := db.QueryContext(ctx, `SELECT service_name, repo_url, branch FROM service_git_sources`)
	if err != nil {
		return nil, fmt.Errorf("store: list git sources: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []GitSourceSummary
	for rows.Next() {
		var s GitSourceSummary
		if err := rows.Scan(&s.ServiceName, &s.RepoURL, &s.Branch); err != nil {
			return nil, fmt.Errorf("store: list git sources: scan: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list git sources: %w", err)
	}
	return out, nil
}

// marshalGitSourceAdditionalServices serializes m for storage, defaulting
// a nil/empty map to "{}" so the column never holds SQL NULL or an empty
// string, either of which would fail scanGitSource's own json.Unmarshal.
func marshalGitSourceAdditionalServices(m map[string]GitSourceBuild) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("marshal additional services: %w", err)
	}
	return string(b), nil
}

// marshalGitSourceServices serializes m for storage, defaulting a
// nil/empty map to "{}" the same way marshalGitSourceAdditionalServices
// does, for the identical reason (scanGitSource's json.Unmarshal must
// never see SQL NULL or an empty string).
func marshalGitSourceServices(m map[string]spec.Service) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("marshal services: %w", err)
	}
	return string(b), nil
}

// marshalGitSourceDatabases is marshalGitSourceServices' exact
// counterpart for Databases.
func marshalGitSourceDatabases(m map[string]spec.Database) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("marshal databases: %w", err)
	}
	return string(b), nil
}

// DeleteGitSource disconnects serviceName's git source, returning
// ErrGitSourceNotFound if none exists. Known gap, matching
// DeleteBackupTarget's own honestly-documented one: internal/secrets.Manager
// has no delete/revoke operation today, so the deploy token and webhook
// secret this source's connect flow wrote (GitSourceSecretsKey) remain
// in the secrets store, unreferenced and unreachable through this API
// but not actually erased at rest.
func (db *DB) DeleteGitSource(ctx context.Context, serviceName string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM service_git_sources WHERE service_name = ?`, serviceName)
	if err != nil {
		return fmt.Errorf("store: delete git source for %q: %w", serviceName, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete git source for %q: rows affected: %w", serviceName, err)
	}
	if n == 0 {
		return ErrGitSourceNotFound
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM git_push_decisions WHERE service_name = ?`, serviceName); err != nil {
		return fmt.Errorf("store: delete push decisions for %q: %w", serviceName, err)
	}
	return nil
}

// SetGitSourceBuild replaces only a connected source's build settings, so a
// build-settings edit never rewrites its token, services or trigger mode.
func (db *DB) SetGitSourceBuild(ctx context.Context, serviceName, buildType, buildPath, baseDirectory, buildCommand, publishDir string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE service_git_sources SET build_type = ?, build_path = ?, base_directory = ?, build_command = ?, publish_dir = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, buildType, buildPath, baseDirectory, buildCommand, publishDir, serviceName)
	if err != nil {
		return fmt.Errorf("store: set git source %q build: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

// SpecBuild is the spec.Build a push or preview deploy of this source runs:
// the one place BaseDirectory and BuildPath become a context plus a path
// relative to it.
func (g GitSource) SpecBuild() (spec.Build, error) {
	b, err := spec.ResolveGitBuild(g.BuildType, g.BaseDirectory, g.BuildPath)
	if err != nil {
		return spec.Build{}, fmt.Errorf("git source %q build settings: %w", g.ServiceName, err)
	}
	b.Command, b.Publish = g.BuildCommand, g.PublishDir
	// Only a Dockerfile or a static command build can receive these.
	if b.Type == spec.BuildDockerfile || b.RunsStaticBuild() {
		b.Args, b.Secrets = g.BuildArgs, g.BuildSecrets
	}
	return b, nil
}

// SetGitSourceStaticSPA turns single page app mode on or off for a static
// source without touching its other build settings.
func (db *DB) SetGitSourceStaticSPA(ctx context.Context, serviceName string, enabled bool) error {
	return db.setGitSourceBoolColumn(ctx, "static_spa", serviceName, enabled)
}

// StaticOptions is the spec static section this source's build settings imply.
func (g GitSource) StaticOptions() *spec.StaticOptions {
	if !g.StaticSPA || g.BuildType != spec.BuildStatic {
		return nil
	}
	return &spec.StaticOptions{SPA: true}
}

// SetGitSourcePreviewEnabled toggles a connected git source's preview
// environments opt-in; returns ErrGitSourceNotFound if no source is
// connected for serviceName. A separate setter rather than a
// SaveGitSource field, the same "an ordinary edit must never silently
// move it" shape UpdateServiceSuspended already establishes for
// DesiredService.Suspended.
func (db *DB) SetGitSourcePreviewEnabled(ctx context.Context, serviceName string, enabled bool) error {
	return db.setGitSourceBoolColumn(ctx, "preview_enabled", serviceName, enabled)
}

// SetGitSourcePostPRComments toggles a connected git source's GitHub PR
// comment/commit status opt-in (GitSource.PostPRComments's own doc
// comment); returns ErrGitSourceNotFound if no source is connected for
// serviceName. Mirrors SetGitSourcePreviewEnabled exactly, its own
// sibling opt-in toggle.
func (db *DB) SetGitSourcePostPRComments(ctx context.Context, serviceName string, enabled bool) error {
	return db.setGitSourceBoolColumn(ctx, "post_pr_comments", serviceName, enabled)
}

// SetGitSourceDeploySettings replaces a connected source's deploy path
// filters and status reporting flag; it returns ErrGitSourceNotFound if no
// source is connected for serviceName.
func (db *DB) SetGitSourceDeploySettings(ctx context.Context, serviceName string, paths, pathsIgnore []string, reportStatus bool) error {
	pathsJSON, err := json.Marshal(nonNilStrings(paths))
	if err != nil {
		return fmt.Errorf("store: set source %q deploy settings: %w", serviceName, err)
	}
	ignoreJSON, err := json.Marshal(nonNilStrings(pathsIgnore))
	if err != nil {
		return fmt.Errorf("store: set source %q deploy settings: %w", serviceName, err)
	}
	report := 0
	if reportStatus {
		report = 1
	}
	res, err := db.ExecContext(ctx, `
		UPDATE service_git_sources SET deploy_paths = ?, deploy_paths_ignore = ?, report_status = ?, bind_mounts_approved = 0, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, string(pathsJSON), string(ignoreJSON), report, serviceName)
	if err != nil {
		return fmt.Errorf("store: set source %q deploy settings: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

// SetGitSourceTriggerPatterns replaces a connected source's tag and branch
// trigger patterns; it returns ErrGitSourceNotFound if none is connected.
func (db *DB) SetGitSourceTriggerPatterns(ctx context.Context, serviceName, tagPattern, branchPattern string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE service_git_sources SET trigger_tag_pattern = ?, trigger_branch_pattern = ?, bind_mounts_approved = 0, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, tagPattern, branchPattern, serviceName)
	if err != nil {
		return fmt.Errorf("store: set source %q trigger patterns: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

// SetGitSourceCIGate replaces a connected source's CI wait flag and required
// check names; it returns ErrGitSourceNotFound if no source is connected.
func (db *DB) SetGitSourceCIGate(ctx context.Context, serviceName string, wait bool, checks []string) error {
	checksJSON, err := json.Marshal(nonNilStrings(checks))
	if err != nil {
		return fmt.Errorf("store: set source %q ci gate: %w", serviceName, err)
	}
	flag := 0
	if wait {
		flag = 1
	}
	res, err := db.ExecContext(ctx, `
		UPDATE service_git_sources SET wait_for_ci = ?, ci_required_checks = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, flag, string(checksJSON), serviceName)
	if err != nil {
		return fmt.Errorf("store: set source %q ci gate: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

// SetGitSourceFetchExtras sets whether builds fetch submodules and LFS
// objects; it returns ErrGitSourceNotFound if no source is connected.
func (db *DB) SetGitSourceFetchExtras(ctx context.Context, serviceName string, submodules, lfs bool) error {
	res, err := db.ExecContext(ctx, `
		UPDATE service_git_sources SET fetch_submodules = ?, fetch_lfs = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, boolInt(submodules), boolInt(lfs), serviceName)
	if err != nil {
		return fmt.Errorf("store: set source %q fetch extras: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

// SetGitSourceTriggerMode stores which events deploy; it returns
// ErrGitSourceNotFound if no source is connected.
func (db *DB) SetGitSourceTriggerMode(ctx context.Context, serviceName, mode string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE service_git_sources SET trigger_mode = ?, bind_mounts_approved = 0, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, mode, serviceName)
	if err != nil {
		return fmt.Errorf("store: set source %q trigger mode: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

// SetGitSourceAppAuth records whether non-request flows may clone the source
// with the GitHub App; it returns ErrGitSourceNotFound if none is connected.
func (db *DB) SetGitSourceAppAuth(ctx context.Context, serviceName string, allowed bool) error {
	return db.setGitSourceBoolColumn(ctx, "app_auth", serviceName, allowed)
}

// SetGitSourceConnection records which provider connection a source's
// repository was picked from.
func (db *DB) SetGitSourceConnection(ctx context.Context, serviceName, connectionID string) error {
	res, err := db.ExecContext(ctx, `UPDATE service_git_sources SET connection_id = ? WHERE service_name = ?`, connectionID, serviceName)
	if err != nil {
		return fmt.Errorf("store: set git source %q connection: %w", serviceName, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

// ErrGitSourceChanged is returned when a source is no longer the one a repoint was planned for.
var ErrGitSourceChanged = errors.New("store: git source changed")

// RepointGitSource moves a source to next's address, branch, connection, app auth and bind mount
// approval and seeds the seen head, all in one transaction. It writes nothing when the row is not was.
func (db *DB) RepointGitSource(ctx context.Context, was, next GitSource, head string, at time.Time) error {
	name := was.ServiceName
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: repoint git source %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := scanGitSource(tx.QueryRowContext(ctx, selectGitSource, name).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGitSourceNotFound
	}
	if err != nil {
		return fmt.Errorf("store: repoint git source %q: load: %w", name, err)
	}
	if !reflect.DeepEqual(*cur, was) {
		return ErrGitSourceChanged
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE service_git_sources SET repo_url = ?, branch = ?, connection_id = ?, app_auth = ?, bind_mounts_approved = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, next.RepoURL, next.Branch, next.ConnectionID, boolInt(next.AppAuth), boolInt(next.BindMountsApproved), name); err != nil {
		return fmt.Errorf("store: repoint git source %q: %w", name, err)
	}
	seen := formatOptionalTime(at)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO git_source_reliability (service_name, last_seen_head, last_seen_at, last_polled_at, poll_error) VALUES (?, ?, ?, ?, '')
		ON CONFLICT (service_name) DO UPDATE SET
			last_seen_head = excluded.last_seen_head,
			last_seen_at = excluded.last_seen_at,
			last_polled_at = excluded.last_polled_at,
			poll_error = excluded.poll_error
	`, name, head, seen, seen); err != nil {
		return fmt.Errorf("store: repoint git source %q: seed head: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: repoint git source %q: commit: %w", name, err)
	}
	return nil
}

// ListGitSourcesByConnection returns the service names of every source
// recorded against connectionID.
func (db *DB) ListGitSourcesByConnection(ctx context.Context, connectionID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT service_name FROM service_git_sources WHERE connection_id = ? ORDER BY service_name`, connectionID)
	if err != nil {
		return nil, fmt.Errorf("store: list git sources for connection %q: %w", connectionID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("store: list git sources for connection %q: scan: %w", connectionID, err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// RelinkOrphanedGitSources points sources whose recorded connection no
// longer exists, and whose repository is on host, at connectionID. It
// returns how many sources it moved.
// Team scoped sources are skipped so a new connection's token never reaches them.
func (db *DB) RelinkOrphanedGitSources(ctx context.Context, host, connectionID string) (int, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT s.service_name, s.repo_url FROM service_git_sources s
		WHERE s.connection_id != '' AND s.app_auth != 0 AND NOT EXISTS (SELECT 1 FROM git_provider_connections c WHERE c.id = s.connection_id)`)
	if err != nil {
		return 0, fmt.Errorf("store: find orphaned git sources: %w", err)
	}
	var names []string
	for rows.Next() {
		var name, repoURL string
		if err := rows.Scan(&name, &repoURL); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("store: find orphaned git sources: scan: %w", err)
		}
		if RepoHost(repoURL) == host {
			names = append(names, name)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("store: find orphaned git sources: %w", err)
	}
	_ = rows.Close()
	for _, n := range names {
		if err := db.SetGitSourceConnection(ctx, n, connectionID); err != nil {
			return 0, fmt.Errorf("store: relink git source %q: %w", n, err)
		}
	}
	return len(names), nil
}

// setGitSourceBoolColumn is SetGitSourcePreviewEnabled/
// SetGitSourcePostPRComments's shared implementation: column is always
// one of this file's own literal column names, never caller/request
// input, so building the query with it is safe.
func (db *DB) setGitSourceBoolColumn(ctx context.Context, column, serviceName string, enabled bool) error {
	value := 0
	if enabled {
		value = 1
	}
	res, err := db.ExecContext(ctx, `
		UPDATE service_git_sources SET `+column+` = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE service_name = ?
	`, value, serviceName)
	if err != nil {
		return fmt.Errorf("store: set git source %q %s: %w", serviceName, column, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set git source %q %s: rows affected: %w", serviceName, column, err)
	}
	if n == 0 {
		return ErrGitSourceNotFound
	}
	return nil
}

func scanGitSource(scan func(dest ...any) error) (*GitSource, error) {
	var (
		g                             GitSource
		additionalJSON, svcJSON       string
		dbJSON                        string
		previewEnabled, postPRComment int
		prCommands, prCommandsForks   int
		reportStatus                  int
		waitForCI                     int
		appAuth                       int
		staticSPA                     int
		fetchSub, fetchLFS, depFilter int
		bindApproved                  int
		ciChecksJSON                  string
		pathsJSON, pathsIgnoreJSON    string
		createdAt, updatedAt          string
	)
	if err := scan(&g.ServiceName, &g.RepoURL, &g.Branch, &g.BuildType, &g.BuildPath, &g.BaseDirectory, &g.BuildCommand, &g.PublishDir, &staticSPA, &additionalJSON, &svcJSON, &dbJSON, &g.TriggerMode, &previewEnabled, &postPRComment, &prCommands, &prCommandsForks, &pathsJSON, &pathsIgnoreJSON, &reportStatus, &createdAt, &updatedAt, &g.ConnectionID, &waitForCI, &ciChecksJSON, &appAuth, &g.TagPattern, &g.BranchPattern, &fetchSub, &fetchLFS, &g.ComposePath, &depFilter, &bindApproved); err != nil {
		return nil, err
	}
	g.PreviewEnabled = previewEnabled != 0
	g.PostPRComments = postPRComment != 0
	g.PRCommentCommands = prCommands != 0
	g.PRCommentCommandsForks = prCommandsForks != 0
	g.ReportStatus = reportStatus != 0
	g.WaitForCI = waitForCI != 0
	g.AppAuth = appAuth != 0
	g.StaticSPA = staticSPA != 0
	g.FetchSubmodules = fetchSub != 0
	g.FetchLFS = fetchLFS != 0
	g.DependencyFilter = depFilter != 0
	g.BindMountsApproved = bindApproved != 0
	if err := json.Unmarshal([]byte(ciChecksJSON), &g.CIRequiredChecks); err != nil {
		return nil, fmt.Errorf("unmarshal ci_required_checks: %w", err)
	}
	if err := json.Unmarshal([]byte(pathsJSON), &g.DeployPaths); err != nil {
		return nil, fmt.Errorf("unmarshal deploy_paths: %w", err)
	}
	if err := json.Unmarshal([]byte(pathsIgnoreJSON), &g.DeployPathsIgnore); err != nil {
		return nil, fmt.Errorf("unmarshal deploy_paths_ignore: %w", err)
	}
	if err := json.Unmarshal([]byte(additionalJSON), &g.AdditionalServices); err != nil {
		return nil, fmt.Errorf("unmarshal additional_services: %w", err)
	}
	if err := json.Unmarshal([]byte(svcJSON), &g.Services); err != nil {
		return nil, fmt.Errorf("unmarshal services_spec: %w", err)
	}
	if err := json.Unmarshal([]byte(dbJSON), &g.Databases); err != nil {
		return nil, fmt.Errorf("unmarshal databases_spec: %w", err)
	}
	var err error
	g.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	g.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	return &g, nil
}
