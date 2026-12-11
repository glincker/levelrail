package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/store"
)

type gitHubAppPendingInstallation struct {
	InstallationID int64  `json:"installation_id"`
	AccountLogin   string `json:"account_login"`
	AccountType    string `json:"account_type"`
}

type connectGitHubAppInstallationRequest struct {
	InstallationID int64 `json:"installation_id"`
}

// lookupGitHubAppInstallation asks GitHub about an installation and refuses
// one that belongs to a different App. status is 0 on success.
func (rt *Router) lookupGitHubAppInstallation(ctx context.Context, conn store.GitHubAppConnection, installationID int64) (found githubapp.InstallationInfo, status int, err error) {
	// ref: 330134a934e7
	privateKeyPEM, err := rt.githubAppSecrets.Resolve(ctx, store.GitHubAppSecretsKey(), "private_key")
	if err != nil {
		return found, http.StatusInternalServerError, fmt.Errorf("resolve github app private key: %w", err)
	}
	appJWT, err := githubapp.SignAppJWT(conn.AppID, []byte(privateKeyPEM), time.Now())
	if err != nil {
		return found, http.StatusInternalServerError, fmt.Errorf("sign github app jwt: %w", err)
	}
	found, err = rt.githubAppClient.GetInstallation(ctx, conn.InstanceURL, appJWT, installationID)
	if err != nil {
		return found, http.StatusBadGateway, fmt.Errorf("get github app installation: %w", err)
	}
	if found.AppID != conn.AppID {
		return found, http.StatusBadRequest, fmt.Errorf("installation %d belongs to app %d, not %d", installationID, found.AppID, conn.AppID)
	}
	return found, 0, nil
}

// githubAppInstallNeedsConfirm reports whether the install redirect must be
// confirmed by hand. Anyone can install a public App and then send a signed-in
// operator a link to this redirect, so a new account is not recorded from it.
func (rt *Router) githubAppInstallNeedsConfirm(ctx context.Context, conn store.GitHubAppConnection, installationID int64, login string) (bool, error) {
	installations, err := rt.githubApp.ListGitHubAppInstallations(ctx)
	if err != nil {
		return false, fmt.Errorf("list github app installations: %w", err)
	}
	if len(installations) == 0 && conn.InstallationID == nil {
		return false, nil
	}
	// A connection from before the installations table only has these columns.
	if (conn.InstallationID != nil && *conn.InstallationID == installationID) ||
		(conn.AccountLogin != nil && strings.EqualFold(*conn.AccountLogin, login)) {
		return false, nil
	}
	for _, in := range installations {
		if in.InstallationID == installationID || strings.EqualFold(in.AccountLogin, login) {
			return false, nil
		}
	}
	if conn.Slug == nil || *conn.Slug == "" {
		return true, nil
	}
	public := rt.githubAppPublic(ctx, conn.InstanceURL, *conn.Slug)
	return public == nil || *public, nil
}

func (rt *Router) recordGitHubAppInstallation(ctx context.Context, installationID int64, found githubapp.InstallationInfo) error {
	// The legacy single-installation columns are still read in places.
	if err := rt.githubApp.UpdateGitHubAppInstallation(ctx, installationID, found.AccountLogin); err != nil {
		return fmt.Errorf("record github app installation: %w", err)
	}
	// account_type has a CHECK constraint, so an unexpected value must not reach it.
	accountType := found.AccountType
	if accountType != "user" && accountType != "organization" {
		accountType = "organization"
	}
	if err := rt.githubApp.UpsertGitHubAppInstallation(ctx, installationID, found.AccountLogin, accountType); err != nil {
		return fmt.Errorf("upsert github app installation: %w", err)
	}
	return nil
}

// pendingGitHubAppInstallation loads the connection and the installation the
// caller names, writing the error response itself when either is unusable.
func (rt *Router) pendingGitHubAppInstallation(w http.ResponseWriter, r *http.Request, installationID int64) (githubapp.InstallationInfo, bool) {
	var none githubapp.InstallationInfo
	if rt.githubAppSecrets == nil {
		writeError(w, http.StatusNotImplemented, "the github app connection requires a master key to be configured on this control plane")
		return none, false
	}
	if installationID <= 0 {
		writeError(w, http.StatusBadRequest, "installation_id must be a positive integer")
		return none, false
	}
	conn, err := rt.githubApp.GetGitHubAppConnection(r.Context())
	if errors.Is(err, store.ErrGitHubAppConnectionNotFound) {
		writeError(w, http.StatusConflict, "no github app is registered on this control plane yet")
		return none, false
	}
	if err != nil {
		rt.internalError(w, "api: get github app connection failed", err)
		return none, false
	}
	found, status, err := rt.lookupGitHubAppInstallation(r.Context(), conn, installationID)
	switch status {
	case 0:
		return found, true
	case http.StatusBadRequest:
		writeError(w, status, "this installation does not belong to this control plane's github app")
	case http.StatusInternalServerError:
		rt.internalError(w, "api: look up github app installation failed", err)
	default:
		rt.logger.Error("api: look up github app installation failed", "error", err.Error(), "installation_id", installationID)
		writeError(w, http.StatusBadGateway, "failed to look up the installation with github; it may still be pending approval")
	}
	return none, false
}

// handlePreviewGitHubAppInstallation names the account behind an installation id.
func (rt *Router) handlePreviewGitHubAppInstallation(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	found, ok := rt.pendingGitHubAppInstallation(w, r, id)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, gitHubAppPendingInstallation{InstallationID: id, AccountLogin: found.AccountLogin, AccountType: found.AccountType})
}

// handleConnectGitHubAppInstallation connects an installation an operator confirmed.
func (rt *Router) handleConnectGitHubAppInstallation(w http.ResponseWriter, r *http.Request) {
	var req connectGitHubAppInstallationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	found, ok := rt.pendingGitHubAppInstallation(w, r, req.InstallationID)
	if !ok {
		return
	}
	rt.invalidateGitRepoCache(r.Context(), gitProviderGitHub)
	if err := rt.recordGitHubAppInstallation(r.Context(), req.InstallationID, found); err != nil {
		rt.internalError(w, "api: connect github app installation failed", err)
		return
	}
	writeJSON(w, http.StatusOK, gitHubAppPendingInstallation{InstallationID: req.InstallationID, AccountLogin: found.AccountLogin, AccountType: found.AccountType})
}
