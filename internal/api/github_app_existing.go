package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

// A GitHub PEM is under 2 KiB; the cap only bounds what a request can make us parse.
const defaultGitHubAppKeyMaxBytes = 16 << 10

var (
	// Orders every change of the App connection and its secrets. Never held across a GitHub call.
	githubAppMu sync.Mutex
	// Orders webhook updates, and is taken before githubAppMu.
	githubAppHookMu sync.Mutex
)

// beginGitHubAppWrite takes githubAppMu and returns a context that outlives the
// request, so a client that goes away cannot leave secrets and row apart.
func beginGitHubAppWrite(ctx context.Context) (context.Context, func()) {
	githubAppMu.Lock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gitAccessTimeout)
	return ctx, func() {
		cancel()
		githubAppMu.Unlock()
	}
}

// currentGitHubApp returns nil when no App is connected.
func (rt *Router) currentGitHubApp(ctx context.Context) (*store.GitHubAppConnection, error) {
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if errors.Is(err, store.ErrGitHubAppConnectionNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get github app connection: %w", err)
	}
	return &conn, nil
}

type existingGitHubAppRequest struct {
	AppID         int64  `json:"app_id"`
	PrivateKeyPEM string `json:"private_key"`
	InstanceURL   string `json:"instance_url,omitempty"`
	// The rest is read only by the connect route. ConnectedAppID is the App a
	// replace expects to overwrite, as the preview reported it.
	Replace        bool  `json:"replace,omitempty"`
	ConnectedAppID int64 `json:"connected_app_id,omitempty"`
	UpdateWebhook  bool  `json:"update_webhook,omitempty"`
}

type gitHubAppPermissionGap struct {
	Name     string `json:"name"`
	Required string `json:"required"`
	Granted  string `json:"granted,omitempty"`
}

type gitHubAppExistingInstallation struct {
	InstallationID int64  `json:"installation_id"`
	AccountLogin   string `json:"account_login"`
	AccountType    string `json:"account_type"`
	Suspended      bool   `json:"suspended"`
	Recorded       bool   `json:"recorded"`
}

type gitHubAppExistingResource struct {
	AppID              int64                           `json:"app_id"`
	Name               string                          `json:"name"`
	Slug               string                          `json:"slug,omitempty"`
	OwnerLogin         string                          `json:"owner_login"`
	OwnerType          string                          `json:"owner_type,omitempty"`
	InstanceURL        string                          `json:"instance_url"`
	Permissions        map[string]string               `json:"permissions"`
	MissingPermissions []gitHubAppPermissionGap        `json:"missing_permissions"`
	WebhookURL         string                          `json:"webhook_url"`
	WebhookURLKnown    bool                            `json:"webhook_url_known"`
	TargetWebhookURL   string                          `json:"target_webhook_url,omitempty"`
	Installations      []gitHubAppExistingInstallation `json:"installations"`
	ConnectedAppID     int64                           `json:"connected_app_id,omitempty"`
	Connected          bool                            `json:"connected"`
	WebhookUpdated     bool                            `json:"webhook_updated"`
	Warnings           []string                        `json:"warnings,omitempty"`
}

// existingGitHubApp is a verified key with everything GitHub said about its App.
type existingGitHubApp struct {
	req           existingGitHubAppRequest
	instanceURL   string
	appJWT        string
	app           githubapp.AppInfo
	installations []githubapp.InstallationInfo
	truncated     bool
	res           gitHubAppExistingResource
}

// handlePreviewExistingGitHubApp verifies a key and describes its App. It stores nothing.
func (rt *Router) handlePreviewExistingGitHubApp(w http.ResponseWriter, r *http.Request) {
	found, ok := rt.inspectExistingGitHubApp(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, found.res)
}

// inspectExistingGitHubApp writes its own error response. No error path may
// carry the request body or GitHub's response back to the caller.
func (rt *Router) inspectExistingGitHubApp(w http.ResponseWriter, r *http.Request) (existingGitHubApp, bool) {
	var out existingGitHubApp
	if rt.githubAppSecrets == nil {
		writeError(w, http.StatusNotImplemented, "the github app connection requires a master key to be configured on this control plane")
		return out, false
	}
	limit := int64(envIntDefault("APP_GITHUB_APP_KEY_MAX_BYTES", defaultGitHubAppKeyMaxBytes))
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(&out.req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return out, false
		}
		writeError(w, http.StatusBadRequest, "invalid request body")
		return out, false
	}
	key := []byte(strings.TrimSpace(out.req.PrivateKeyPEM))
	if out.req.AppID <= 0 {
		writeError(w, http.StatusBadRequest, "app_id is required")
		return out, false
	}
	if len(key) == 0 || githubapp.ValidatePrivateKeyPEM(key) != nil {
		writeError(w, http.StatusBadRequest, "private_key must be an RSA private key in PEM form")
		return out, false
	}
	instanceURL, err := normalizeGitHubInstanceURL(out.req.InstanceURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return out, false
	}
	out.instanceURL = instanceURL

	ctx := r.Context()
	out.appJWT, err = githubapp.SignAppJWT(out.req.AppID, key, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, "private_key could not sign a request")
		return out, false
	}
	out.app, err = rt.githubAppClient.GetApp(ctx, instanceURL, out.appJWT)
	if err != nil {
		rt.writeExistingGitHubAppError(w, out.req.AppID, err)
		return out, false
	}
	if out.app.ID != out.req.AppID {
		writeError(w, http.StatusBadRequest, "this private key belongs to a different app id")
		return out, false
	}
	out.installations, out.truncated, err = rt.githubAppClient.ListAppInstallations(ctx, instanceURL, out.appJWT)
	if err != nil {
		rt.writeExistingGitHubAppError(w, out.req.AppID, err)
		return out, false
	}
	current, err := rt.currentGitHubApp(ctx)
	if err != nil {
		rt.internalError(w, "api: check existing github app connection failed", err)
		return out, false
	}
	out.res = rt.describeExistingGitHubApp(ctx, out)
	if current != nil {
		out.res.ConnectedAppID = current.AppID
	}
	return out, true
}

func (rt *Router) writeExistingGitHubAppError(w http.ResponseWriter, appID int64, err error) {
	rt.logger.Warn("api: verify existing github app failed", slog.Int64("app_id", appID), slog.String("error", err.Error()))
	var apiErr *gitprovider.APIError
	if errors.As(err, &apiErr) && !apiErr.RateLimited &&
		(apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusNotFound) {
		writeError(w, http.StatusBadRequest, "github rejected this private key for app id "+strconv.FormatInt(appID, 10))
		return
	}
	writeError(w, http.StatusBadGateway, "could not verify the app with github")
}

func (rt *Router) describeExistingGitHubApp(ctx context.Context, found existingGitHubApp) gitHubAppExistingResource {
	res := gitHubAppExistingResource{
		AppID:              found.app.ID,
		Name:               found.app.Name,
		Slug:               found.app.Slug,
		OwnerLogin:         found.app.OwnerLogin,
		OwnerType:          found.app.OwnerType,
		InstanceURL:        found.instanceURL,
		Permissions:        found.app.Permissions,
		MissingPermissions: missingGitHubAppPermissions(rt.githubAppManifestConfig.DefaultPermissions, found.app.Permissions),
		Installations:      make([]gitHubAppExistingInstallation, 0, len(found.installations)),
	}
	if hook, err := rt.githubAppClient.GetHookConfigURL(ctx, found.instanceURL, found.appJWT); err != nil {
		res.Warnings = append(res.Warnings, "could not read the app's current webhook url")
	} else {
		res.WebhookURL, res.WebhookURLKnown = hook, true
	}
	// Empty without a primary domain: there is nowhere to point the webhook.
	if base, err := rt.controlPlaneBaseURL(ctx); err == nil {
		res.TargetWebhookURL = base + githubHookPath
	}
	for _, in := range found.installations {
		res.Installations = append(res.Installations, gitHubAppExistingInstallation{
			InstallationID: in.ID, AccountLogin: in.AccountLogin, AccountType: in.AccountType,
			Suspended: in.SuspendedAt != "",
		})
	}
	return res
}

var githubPermissionRank = map[string]int{"read": 1, "write": 2, "admin": 3}

func missingGitHubAppPermissions(required, granted map[string]string) []gitHubAppPermissionGap {
	gaps := []gitHubAppPermissionGap{}
	for name, level := range required {
		if githubPermissionRank[granted[name]] < githubPermissionRank[level] {
			gaps = append(gaps, gitHubAppPermissionGap{Name: name, Required: level, Granted: granted[name]})
		}
	}
	sort.Slice(gaps, func(i, j int) bool { return gaps[i].Name < gaps[j].Name })
	return gaps
}
