package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

// handleConnectExistingGitHubApp saves an App the operator already owns. The
// App's webhook is touched only when update_webhook is set.
func (rt *Router) handleConnectExistingGitHubApp(w http.ResponseWriter, r *http.Request) {
	found, ok := rt.inspectExistingGitHubApp(w, r)
	if !ok {
		return
	}
	req, res := found.req, found.res
	if req.UpdateWebhook && res.TargetWebhookURL == "" {
		writeError(w, http.StatusConflict, "set a primary domain in ingress settings before updating the app's webhook url")
		return
	}
	// Anyone can install a public App, so strangers' accounts wait for a confirm.
	private := false
	if found.app.Slug != "" {
		public := rt.githubAppPublic(r.Context(), found.instanceURL, found.app.Slug)
		private = public != nil && !*public
	}

	sameApp, ok := rt.saveExistingGitHubApp(w, r, found, private, &res)
	if !ok {
		return
	}
	res.Connected, res.ConnectedAppID = true, req.AppID
	if req.UpdateWebhook {
		rt.updateExistingGitHubAppWebhook(r.Context(), found, &res)
	} else if !sameApp {
		res.Warnings = append(res.Warnings, "the app's webhook was left unchanged, so check re-runs do not reach this server")
	}
	writeJSON(w, http.StatusOK, res)
}

// saveExistingGitHubApp checks the connection the caller expects to replace,
// then stores the key, the connection and its installations together. It writes
// its own error response.
func (rt *Router) saveExistingGitHubApp(w http.ResponseWriter, r *http.Request, found existingGitHubApp, private bool, res *gitHubAppExistingResource) (sameApp, ok bool) {
	sealer, ok := rt.githubAppSecrets.(backupSecretsSealer)
	if !ok {
		writeError(w, http.StatusNotImplemented, "an existing github app cannot be connected on this control plane")
		return false, false
	}
	ctx, done := beginGitHubAppWrite(r.Context())
	defer done()

	// Read again: the connection may have changed while GitHub was asked.
	current, err := rt.currentGitHubApp(ctx)
	if err != nil {
		rt.internalError(w, "api: check existing github app connection failed", err)
		return false, false
	}
	var currentID int64
	if current != nil {
		currentID = current.AppID
	}
	if current != nil && !found.req.Replace {
		writeError(w, http.StatusConflict, "a github app is already connected (app id "+strconv.FormatInt(currentID, 10)+"); set replace and connected_app_id to overwrite it")
		return false, false
	}
	if found.req.Replace && found.req.ConnectedAppID != currentID {
		writeError(w, http.StatusConflict, "connected_app_id does not match the connected github app; preview again before replacing it")
		return false, false
	}
	known, err := rt.githubApp.ListGitHubAppInstallations(ctx)
	if err != nil {
		rt.internalError(w, "api: list github app installations failed", err)
		return false, false
	}

	sameApp = current != nil && current.AppID == found.app.ID && current.InstanceURL == found.instanceURL
	save := planExistingGitHubApp(found, private, sameApp, current, known, res)
	rt.invalidateGitRepoCache(ctx, gitProviderGitHub)
	defer rt.invalidateGitRepoCache(ctx, gitProviderGitHub)
	err = sealer.SetValueWith(ctx, store.GitHubAppSecretsKey(), "private_key", strings.TrimSpace(found.req.PrivateKeyPEM), func(sealed []byte) error {
		save.SealedPrivateKey = sealed
		return rt.githubApp.ReplaceGitHubApp(ctx, save)
	})
	if err != nil {
		rt.internalError(w, "api: save existing github app failed", err, slog.Int64("app_id", found.app.ID))
		return false, false
	}
	return sameApp, true
}

// planExistingGitHubApp decides which installations to record, marking them in
// res and warning about the rest.
func planExistingGitHubApp(found existingGitHubApp, private, sameApp bool, current *store.GitHubAppConnection, known []store.GitHubAppInstallation, res *gitHubAppExistingResource) store.GitHubAppReplacement {
	var record []githubapp.InstallationInfo
	for i, in := range found.installations {
		// Another App's rows say nothing about who may use this one.
		trusted := private || strings.EqualFold(in.AccountLogin, found.app.OwnerLogin) ||
			(sameApp && slices.ContainsFunc(known, func(k store.GitHubAppInstallation) bool { return k.InstallationID == in.ID }))
		if !trusted {
			res.Warnings = append(res.Warnings, fmt.Sprintf("installation %d (%s) was not connected; confirm it with github-app installations confirm %d", in.ID, in.AccountLogin, in.ID))
			continue
		}
		res.Installations[i].Recorded = true
		record = append(record, in)
	}

	save := store.GitHubAppReplacement{
		Connection: store.GitHubAppConnection{
			AppID:       found.app.ID,
			ClientID:    found.app.ClientID,
			InstanceURL: found.instanceURL,
			CreatedAt:   time.Now().UTC().Format(time.RFC3339),
		},
		// A key rotation keeps the App's other secrets; another App's must not survive.
		KeepOtherSecrets: sameApp,
	}
	if found.app.Slug != "" {
		save.Connection.Slug = &found.app.Slug
	}
	if primary, ok := primaryGitHubInstallation(record, found.app.OwnerLogin, current, sameApp); ok {
		save.Connection.InstallationID, save.Connection.AccountLogin = &primary.ID, &primary.AccountLogin
	}
	for _, in := range record {
		// account_type has a CHECK constraint.
		accountType := in.AccountType
		if accountType != "user" && accountType != "organization" {
			accountType = "organization"
		}
		save.Installations = append(save.Installations, store.GitHubAppInstallation{
			InstallationID: in.ID, AccountLogin: in.AccountLogin, AccountType: accountType,
		})
	}
	// Another App's rows all go. The same App loses only what GitHub no longer
	// lists, which a truncated list cannot prove.
	for _, k := range known {
		listed := slices.ContainsFunc(record, func(in githubapp.InstallationInfo) bool { return in.ID == k.InstallationID })
		if !listed && (!sameApp || !found.truncated) {
			save.RemoveInstallationIDs = append(save.RemoveInstallationIDs, k.ID)
		}
	}
	return save
}

// updateExistingGitHubAppWebhook points the App's webhook here. The App is
// already connected, so every failure is a warning on res.
func (rt *Router) updateExistingGitHubAppWebhook(ctx context.Context, found existingGitHubApp, res *gitHubAppExistingResource) {
	const rerun = "run it again with replace and update_webhook"
	appID := slog.Int64("app_id", found.app.ID)
	secret, err := randomToken()
	if err != nil {
		rt.logger.Error("api: generate github app webhook secret failed", appID, slog.String("error", err.Error()))
		res.Warnings = append(res.Warnings, "connected, but the webhook url is unchanged; "+rerun)
		return
	}

	// Two updates must store their secrets in the order GitHub took them.
	githubAppHookMu.Lock()
	defer githubAppHookMu.Unlock()
	// A client that goes away must not stop this between GitHub and the store.
	ctx = context.WithoutCancel(ctx)
	patchCtx, cancel := context.WithTimeout(ctx, gitAccessTimeout)
	defer cancel()
	if err := rt.githubAppClient.UpdateHookConfig(patchCtx, found.instanceURL, found.appJWT, res.TargetWebhookURL, secret); err != nil {
		rt.logger.Warn("api: update github app webhook failed", appID, slog.String("error", err.Error()))
		var apiErr *gitprovider.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode < http.StatusInternalServerError {
			res.Warnings = append(res.Warnings, "connected, but github did not accept the webhook change; the webhook url is unchanged")
			return
		}
		res.WebhookURL, res.WebhookURLKnown = "", false
		res.Warnings = append(res.Warnings, "connected, but the state of the app's webhook is unknown because github did not answer; "+rerun)
		return
	}
	res.WebhookURL, res.WebhookURLKnown = res.TargetWebhookURL, true

	if err := rt.storeExistingGitHubAppWebhookSecret(ctx, found, secret); err != nil {
		rt.logger.Error("api: store github app webhook_secret failed", appID, slog.String("error", err.Error()))
		res.Warnings = append(res.Warnings, "github accepted the webhook change, but its new secret was not stored here; "+rerun)
		return
	}
	res.WebhookUpdated = true
}

func (rt *Router) storeExistingGitHubAppWebhookSecret(ctx context.Context, found existingGitHubApp, secret string) error {
	ctx, done := beginGitHubAppWrite(ctx)
	defer done()
	current, err := rt.currentGitHubApp(ctx)
	if err != nil {
		return err
	}
	if current == nil || current.AppID != found.app.ID || current.InstanceURL != found.instanceURL {
		return errors.New("the github app connection changed during the webhook update")
	}
	if err := rt.githubAppSecrets.SetValue(ctx, store.GitHubAppSecretsKey(), "webhook_secret", secret); err != nil {
		return fmt.Errorf("store webhook secret: %w", err)
	}
	return nil
}

// primaryGitHubInstallation picks the one the single-installation columns hold:
// the current one on a key rotation, else the owner's, else the first.
func primaryGitHubInstallation(record []githubapp.InstallationInfo, owner string, current *store.GitHubAppConnection, sameApp bool) (githubapp.InstallationInfo, bool) {
	if len(record) == 0 {
		return githubapp.InstallationInfo{}, false
	}
	if sameApp && current.InstallationID != nil {
		for _, in := range record {
			if in.ID == *current.InstallationID {
				return in, true
			}
		}
	}
	for _, in := range record {
		if strings.EqualFold(in.AccountLogin, owner) {
			return in, true
		}
	}
	return record[0], true
}
