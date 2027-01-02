package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ghrunner"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	githubHookPath          = "/api/v1/github-app/webhook"
	githubHookScope         = "github-app"
	githubHookIgnored       = "ignored: no app tracks this installation and repository\n"
	githubHookRerunAccepted = "check rerequest accepted\n"
)

// githubAppWebhookSecret returns the App's webhook secret, or "" when no App is
// connected. A disconnect keeps stored secrets, so the connection row decides.
func (rt *Router) githubAppWebhookSecret(ctx context.Context) (string, store.GitHubAppConnection, error) {
	// ref: ae858ecc882e
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if errors.Is(err, store.ErrGitHubAppConnectionNotFound) {
		return "", conn, nil
	}
	if err != nil {
		return "", conn, err
	}
	secret, err := rt.githubAppSecrets.Resolve(ctx, store.GitHubAppSecretsKey(), "webhook_secret")
	if err != nil {
		rt.logger.Warn("api: github app webhook: no webhook secret available", slog.String("error", err.Error()))
		return "", conn, nil
	}
	return secret, conn, nil
}

// handleGitHubAppWebhook serves the App's own webhook. It is unauthenticated by
// design: the App's HMAC signature stands in for a session.
func (rt *Router) handleGitHubAppWebhook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	ip := clientIP(r)
	if rt.webhookIPRateLimit != nil {
		if allowed, retryAfter := rt.webhookIPRateLimit.allow(ip); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}
	}
	if rt.webhookRateLimit != nil {
		if allowed, retryAfter := rt.webhookRateLimit.allow(ip + "|" + githubHookScope); !allowed {
			writeRateLimited(w, retryAfter)
			return
		}
	}
	if rt.githubAppSecrets == nil {
		writeError(w, http.StatusNotImplemented, "the github app connection requires a master key to be configured on this control plane")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, webhook.MaxPayloadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "cannot read request body")
		return
	}
	if len(body) > webhook.MaxPayloadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	secret, conn, err := rt.githubAppWebhookSecret(r.Context())
	if err != nil {
		rt.internalError(w, "api: github app webhook: load connection failed", err)
		return
	}
	if secret == "" || !webhook.VerifySignature([]byte(secret), body, r.Header.Get(webhook.HeaderHubSignature256)) {
		rt.logger.Warn("api: github app webhook: signature verification failed", slog.String("remote_addr", r.RemoteAddr))
		writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	status, message := rt.processGitHubAppWebhook(r.Context(), conn, body, r.Header)
	if status >= http.StatusBadRequest {
		writeError(w, status, strings.TrimSpace(message))
		return
	}
	w.WriteHeader(status)
	if _, err := io.WriteString(w, message); err != nil {
		rt.logger.Warn("api: github app webhook: write response failed", slog.String("error", err.Error()))
	}
}

// processGitHubAppWebhook runs on a signature-verified body and handles check
// rerequests and workflow jobs; every other event is acknowledged and dropped.
func (rt *Router) processGitHubAppWebhook(ctx context.Context, conn store.GitHubAppConnection, body []byte, header http.Header) (status int, message string) {
	if isGitHubPingEvent(header) {
		return http.StatusOK, "ping event acknowledged\n"
	}
	if header.Get(webhook.HeaderGitHubEvent) == ghrunner.Event {
		return rt.processWorkflowJob(ctx, conn, body)
	}
	if !webhook.IsCheckEvent(header) {
		return http.StatusOK, "ignored: event not handled\n"
	}
	ev, err := webhook.ParseCheckEvent(body)
	if err == nil && ev.Action != "rerequested" {
		return http.StatusOK, "ignored: not a check rerequest\n"
	}
	if err != nil || ev.InstallationID <= 0 {
		return http.StatusBadRequest, "malformed payload"
	}
	deliveryID := webhookDeliveryID(header)
	if deliveryID == "" {
		return http.StatusBadRequest, "missing delivery id"
	}
	// The delivery header is unsigned, so the body is claimed as well.
	now, window := time.Now(), rt.webhookReplayWindow(ctx)
	idKey := githubHookScope + "|delivery|" + deliveryID
	bodyKey := webhookBodyKey(githubHookScope, "", body)
	if !rt.webhookBodies.claim(idKey, now, window) {
		return http.StatusOK, webhookNoteDuplicate + "\n"
	}
	if !rt.webhookBodies.claim(bodyKey, now, window) {
		return http.StatusOK, webhookNoteReplayedBody + "\n"
	}
	// Held claims cannot expire while the dispatch is still running.
	rt.webhookBodies.hold(idKey)
	rt.webhookBodies.hold(bodyKey)
	// These claims only stop concurrent copies. Replays are refused by the stored per app claim, which
	// is released when a permission lookup fails so that GitHub's Redeliver works.
	defer func() {
		rt.webhookBodies.release(idKey)
		rt.webhookBodies.release(bodyKey)
	}()
	return rt.dispatchGitHubAppCheck(ctx, conn, ev, body)
}

// githubAppInstallationOwns reports whether installationID is the installation
// that tokens for owner are minted from.
func (rt *Router) githubAppInstallationOwns(ctx context.Context, conn store.GitHubAppConnection, installationID int64, owner string) (bool, error) {
	installations, err := rt.githubApp.ListGitHubAppInstallations(ctx)
	if err != nil {
		return false, err
	}
	known := false
	for _, in := range installations {
		if strings.EqualFold(in.AccountLogin, owner) {
			// A reconnected App leaves older rows behind, so any row with this id counts.
			if in.InstallationID == installationID {
				return true, nil
			}
			known = true
		}
	}
	if known {
		return false, nil
	}
	return conn.InstallationID != nil && *conn.InstallationID == installationID &&
		conn.AccountLogin != nil && strings.EqualFold(*conn.AccountLogin, owner), nil
}

// githubAppCheckApps returns the apps whose git source is the event's
// repository on the connected instance and which own a matching run.
func (rt *Router) githubAppCheckApps(ctx context.Context, conn store.GitHubAppConnection, ev webhook.CheckRerunEvent) ([]string, error) {
	owner, repo, ok := strings.Cut(ev.RepoFullName, "/")
	if !ok || owner == "" || repo == "" {
		return nil, nil
	}
	owns, err := rt.githubAppInstallationOwns(ctx, conn, ev.InstallationID, owner)
	if err != nil || !owns {
		return nil, err
	}
	instanceURL := conn.InstanceURL
	if instanceURL == "" {
		instanceURL = "https://github.com"
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		return nil, err
	}
	st, ok := rt.pipelineStore.(checkRerunStore)
	if !ok {
		return nil, nil
	}
	var names []string
	for _, s := range sources {
		o, n, onInstance := githubOwnerRepoFromURL(s.RepoURL, instanceURL)
		if !onInstance || !strings.EqualFold(o+"/"+n, ev.RepoFullName) {
			continue
		}
		runs, err := checkRerunTargets(ctx, st, s.ServiceName, ev)
		if err != nil && !errors.Is(err, store.ErrPipelineRunNotFound) {
			return nil, err
		}
		if len(runs) > 0 {
			names = append(names, s.ServiceName)
		}
	}
	return names, nil
}

// dispatchGitHubAppCheck hands each matching app to the per-app rerun path, so
// its switches, permission lookup, rate limits and run rules all apply.
func (rt *Router) dispatchGitHubAppCheck(ctx context.Context, conn store.GitHubAppConnection, ev webhook.CheckRerunEvent, body []byte) (int, string) {
	names, err := rt.githubAppCheckApps(ctx, conn, ev)
	if err != nil {
		rt.logger.Error("api: github app webhook: resolve apps failed", slog.String("error", err.Error()))
		return http.StatusInternalServerError, "internal error"
	}
	status, message := http.StatusOK, githubHookIgnored
	failed := false
	for _, name := range names {
		gs, err := rt.gitSources.GetGitSource(ctx, name)
		if err != nil {
			rt.logger.Error("api: github app webhook: load git source failed", slog.String("error", err.Error()), slog.String("app_name", name))
			failed = true
			continue
		}
		s, m := rt.handleCheckWebhook(ctx, name, *gs, body)
		switch {
		case s >= http.StatusInternalServerError:
			failed = true
		case s == http.StatusAccepted:
			status, message = s, githubHookRerunAccepted
		case status != http.StatusAccepted:
			status, message = s, m
		}
	}
	if failed {
		return http.StatusInternalServerError, "internal error"
	}
	return status, message
}
