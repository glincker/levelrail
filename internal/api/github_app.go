package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

// GitHubAppStore is the store surface the GitHub App connection
// handlers need. *store.DB satisfies this structurally, part of the
// core Store interface (github_app_connections always exists as a
// table even when empty, the same "core store, not an optional
// plug-in" shape ingressSettings/domains already establish).
type GitHubAppStore interface {
	GetGitHubAppConnection(ctx context.Context) (store.GitHubAppConnection, error)
	SaveGitHubAppConnection(ctx context.Context, c store.GitHubAppConnection) error
	UpdateGitHubAppInstallation(ctx context.Context, installationID int64, accountLogin string) error
	DeleteGitHubAppConnection(ctx context.Context) error
	UpsertGitHubAppInstallation(ctx context.Context, installationID int64, accountLogin, accountType string) error
	ListGitHubAppInstallations(ctx context.Context) ([]store.GitHubAppInstallation, error)
	DeleteGitHubAppInstallation(ctx context.Context, id int64) error
	ReplaceGitHubApp(ctx context.Context, r store.GitHubAppReplacement) error
}

// GitHubAppSecrets is the surface the GitHub App handlers need from
// internal/secrets.Manager: both SetValue (storing client_secret/
// webhook_secret/private_key right after a successful code exchange)
// and Resolve (decrypting the private key back out, in memory only,
// immediately before signing a JWT). A different shape from
// BackupSecretsSetter (set-only) and internal/backup.SecretsResolver
// (resolve-only): this is the one credential-bearing feature in this
// codebase that both writes and reads back through internal/secrets
// from inside internal/api itself, because minting a fresh installation
// token on every repo/branch-listing call (see github_app_repos.go)
// needs the private key synchronously in the same request, not on a
// separate worker path the way internal/backup.Runner's own Resolve
// calls are. *secrets.Manager satisfies this structurally.
type GitHubAppSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// GitHubAppClient is the surface internal/api needs from
// internal/githubapp.Client: manifest code exchange, installation
// lookup and token minting, repo/branch listing, repo webhook
// registration, and posting a preview deploy's own PR comment/commit
// status (preview_environments_github.go). *githubapp.Client satisfies
// this structurally; tests substitute a hand-written fake
// (github_app_test.go), the same "narrow, consumer-defined interface"
// shape every other external-system boundary in this package uses
// (Builder, DockerPinger, BackupRunner).
type GitHubAppClient interface {
	CheckInstanceReachable(ctx context.Context, instanceURL string) error
	ExchangeManifestCode(ctx context.Context, instanceURL, code string) (githubapp.Credentials, error)
	GetApp(ctx context.Context, instanceURL, appJWT string) (githubapp.AppInfo, error)
	GetHookConfigURL(ctx context.Context, instanceURL, appJWT string) (string, error)
	UpdateHookConfig(ctx context.Context, instanceURL, appJWT, hookURL, secret string) error
	ListAppInstallations(ctx context.Context, instanceURL, appJWT string) ([]githubapp.InstallationInfo, bool, error)
	GetInstallation(ctx context.Context, instanceURL, appJWT string, installationID int64) (githubapp.InstallationInfo, error)
	MintInstallationToken(ctx context.Context, instanceURL, appJWT string, installationID int64) (githubapp.InstallationToken, error)
	ListInstallationRepos(ctx context.Context, instanceURL, token string, opts githubapp.ListOptions) ([]githubapp.Repo, githubapp.ListResult, error)
	GetRepo(ctx context.Context, instanceURL, token, owner, repo string) (githubapp.Repo, error)
	ListBranches(ctx context.Context, instanceURL, token, owner, repo string) ([]githubapp.Branch, error)
	CreateRepoWebhook(ctx context.Context, instanceURL, token, owner, repo, hookURL, secret string) error
	CreateIssueComment(ctx context.Context, instanceURL, token, owner, repo string, number int, body string) (int64, error)
	ListIssueComments(ctx context.Context, instanceURL, token, owner, repo string, number int) ([]gitprovider.Comment, error)
	UpdateIssueComment(ctx context.Context, instanceURL, token, owner, repo string, commentID int64, body string) error
	CreateCommitStatus(ctx context.Context, instanceURL, token, owner, repo, sha string, state githubapp.CommitStatusState, targetURL, description, statusContext string) error
	GetPullRequest(ctx context.Context, instanceURL, token, owner, repo string, number int) (githubapp.PullRequest, error)
	GetCollaboratorPermission(ctx context.Context, instanceURL, token, owner, repo, login string) (string, error)
}

// gitHubAppStatusResource is the wire shape for GET /api/v1/github-app.
// Deliberately no secret fields (client_secret/webhook_secret/
// private_key never leave internal/secrets through this or any other
// response body): AppID and ClientID are the only identity fields
// echoed back, both non-secret per this feature's own store design
// (migrations/0034_github_app_connection.sql's own comment).
type gitHubAppStatusResource struct {
	Connected bool   `json:"connected"`
	AppID     int64  `json:"app_id,omitempty"`
	ClientID  string `json:"client_id,omitempty"`
	// InstanceURL is "https://github.com" for every connection until
	// GitHub Enterprise Server support (migrations/0061), a real GHES
	// base URL after. Empty when not connected, the same shape
	// GitLabAppStatus's own instance_url already has.
	InstanceURL string `json:"instance_url,omitempty"`
	Installed   bool   `json:"installed"`
	// InstallationStatus is set only when the local row has an
	// InstallationID and a live GitHub check actually ran: "installed",
	// "suspended", or "not_found". Empty when there's nothing to check
	// yet, or the check itself couldn't run (see handleGetGitHubAppStatus).
	InstallationStatus string `json:"installation_status,omitempty"`
	AccountLogin       string `json:"account_login,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
	// BaseURL is controlPlaneBaseURL's own result, empty when no primary
	// domain is configured yet. Surfaced here so the frontend can show
	// exactly what host the automated flow's callback/webhook URLs will
	// point at before the operator clicks through to GitHub, rather than
	// discovering a domain mismatch only after GitHub redirects back to
	// an address that isn't this running instance.
	BaseURL string `json:"base_url,omitempty"`
	// WebhookURL is where the App's own webhook must point for check re-runs.
	WebhookURL string `json:"webhook_url,omitempty"`
	// WebhookReady reports a stored signing secret, not GitHub's active toggle.
	WebhookReady bool `json:"webhook_ready"`
}

// handleGetGitHubAppStatus handles GET /api/v1/github-app: the
// connection status the settings page renders (not connected /
// connected as <account> / connected but not yet installed).
// AbilityRoot: see router.go's own route registration comment for why
// every GitHub App connection route, including this read, shares the
// same tier as PUT /api/v1/settings/ingress rather than the plain
// AbilityRead visibility tier most other GET routes use.
func (rt *Router) handleGetGitHubAppStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// Ignored error: an unconfigured primary domain is a real, common
	// state (surfaced to the frontend as an empty BaseURL, not a 500),
	// not a store failure worth logging.
	baseURL, _ := rt.controlPlaneBaseURL(ctx)

	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if errors.Is(err, store.ErrGitHubAppConnectionNotFound) {
		writeJSON(w, http.StatusOK, gitHubAppStatusResource{Connected: false, BaseURL: baseURL})
		return
	}
	if err != nil {
		rt.internalError(w, "api: get github app connection status failed", err)
		return
	}

	resource := gitHubAppStatusResource{
		Connected:   true,
		AppID:       conn.AppID,
		ClientID:    conn.ClientID,
		InstanceURL: conn.InstanceURL,
		CreatedAt:   conn.CreatedAt,
		BaseURL:     baseURL,
	}
	if baseURL != "" {
		resource.WebhookURL = baseURL + githubHookPath
	}
	if rt.githubAppSecrets != nil {
		secret, _, err := rt.githubAppWebhookSecret(ctx)
		resource.WebhookReady = err == nil && secret != ""
	}
	if conn.InstallationID != nil {
		resource.Installed = true
	}
	if conn.AccountLogin != nil {
		resource.AccountLogin = *conn.AccountLogin
	}

	// Live check, on demand: without this, an operator who suspends or
	// uninstalls the App on GitHub's own side keeps seeing "installed"
	// here indefinitely, with the first real signal buried in a build or
	// webhook failure instead. Only runs when there's an installation to
	// check and a private key to sign the App JWT with; a check failure
	// (network blip, secret not yet resolvable) falls back to the local
	// row's state rather than flipping a working connection to look
	// broken.
	if conn.InstallationID != nil && rt.githubAppSecrets != nil {
		state, accountLogin, checkErr := rt.checkGitHubAppInstallation(ctx, conn, *conn.InstallationID)
		if checkErr != nil {
			rt.logger.Warn("api: check github app installation status failed, showing last known state",
				slog.String("error", checkErr.Error()), slog.Int64("installation_id", *conn.InstallationID))
		} else {
			resource.InstallationStatus = string(state)
			resource.Installed = state == githubAppInstallationInstalled
			if accountLogin != "" {
				resource.AccountLogin = accountLogin
			}
		}
	}
	writeJSON(w, http.StatusOK, resource)
}

// githubAppInstallationState is checkGitHubAppInstallation's result:
// distinguishes an installation GitHub still reports as active from one
// that's suspended or gone entirely, states a plain Installed bool can't
// tell apart.
type githubAppInstallationState string

const (
	githubAppInstallationInstalled githubAppInstallationState = "installed"
	githubAppInstallationSuspended githubAppInstallationState = "suspended"
	githubAppInstallationNotFound  githubAppInstallationState = "not_found"
)

// checkGitHubAppInstallation asks GitHub directly whether installationID
// is still active, rather than trusting conn.InstallationID being
// non-nil: the same App-JWT auth handleGitHubAppInstalled already uses
// to look installations up for real.
func (rt *Router) checkGitHubAppInstallation(ctx context.Context, conn store.GitHubAppConnection, installationID int64) (githubAppInstallationState, string, error) {
	privateKeyPEM, err := rt.githubAppSecrets.Resolve(ctx, store.GitHubAppSecretsKey(), "private_key")
	if err != nil {
		return "", "", fmt.Errorf("resolve github app private key: %w", err)
	}
	appJWT, err := githubapp.SignAppJWT(conn.AppID, []byte(privateKeyPEM), time.Now())
	if err != nil {
		return "", "", fmt.Errorf("sign github app jwt: %w", err)
	}
	info, err := rt.githubAppClient.GetInstallation(ctx, conn.InstanceURL, appJWT, installationID)
	if errors.Is(err, githubapp.ErrInstallationNotFound) {
		return githubAppInstallationNotFound, "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("get github app installation: %w", err)
	}
	if info.SuspendedAt != "" {
		return githubAppInstallationSuspended, info.AccountLogin, nil
	}
	return githubAppInstallationInstalled, info.AccountLogin, nil
}

// handleDisconnectGitHubApp handles DELETE /api/v1/github-app. See
// store.DB.DeleteGitHubAppConnection's own doc comment for the known,
// accepted gap this shares with DeleteBackupTarget: the App's own
// secret values (client_secret/webhook_secret/private_key) are not
// erased from internal/secrets, only the store row that made them
// reachable through this feature. Does not call GitHub to uninstall or
// delete the App on GitHub's own side: this is a local
// "stop trusting this connection" action, not a remote teardown. An
// operator who wants the App itself gone from GitHub must delete it
// from github.com/settings/apps themselves.
func (rt *Router) handleDisconnectGitHubApp(w http.ResponseWriter, r *http.Request) {
	rt.invalidateGitRepoCache(r.Context(), gitProviderGitHub)
	ctx, done := beginGitHubAppWrite(r.Context())
	defer done()
	err := rt.githubApp.DeleteGitHubAppConnection(ctx)
	if errors.Is(err, store.ErrGitHubAppConnectionNotFound) {
		writeError(w, http.StatusNotFound, "no github app is connected")
		return
	}
	if err != nil {
		rt.internalError(w, "api: disconnect github app failed", err)
		return
	}

	// The connection row is gone; the App's client_secret/webhook_secret/
	// private_key must go with it, not linger decryptable under the same
	// sentinel key indefinitely (see DeleteAll's own doc comment). A real
	// connection row is only ever created by handleGitHubAppCallback,
	// itself gated on rt.githubAppSecrets != nil, but this checks again
	// rather than assuming: a row can also reach the store directly
	// (tests, a future migration/import path) without that invariant
	// holding.
	if rt.githubAppSecrets != nil {
		if err := rt.githubAppSecrets.DeleteAll(ctx, store.GitHubAppSecretsKey()); err != nil {
			rt.internalError(w, "api: delete github app secrets failed", err)
			return
		}
	}

	rt.finishGitDisconnect(ctx, w, gitProviderGitHub, false, "Installation tokens are short lived and never stored, so there is nothing to revoke. The App stays installed on GitHub: uninstall it under Settings, Applications, Installed GitHub Apps.", nil)
}
