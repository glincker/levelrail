package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// Both keys live in the git source's encrypted namespace, next to the live secret.
	gitSourceOldSecretKey      = "webhook_secret_old"
	gitSourceOldSecretUntilKey = "webhook_secret_old_until"

	webhookNoteOldSecret = "old secret used"
	// Audit action for a delivery that verified only with the previous secret.
	auditActionWebhookOldSecret = "webhook.old_secret_used" //nolint:gosec // audit action name, not a credential
)

type gitSecretValueDeleter interface {
	DeleteValue(ctx context.Context, serviceName, envKey string) error
}

func (rt *Router) webhookSecretGrace(ctx context.Context) time.Duration {
	// ref: dbc92b7a83ea
	return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyWebhookSecretGrace)
}

// clearOldWebhookSecret removes the previous secret and its deadline; a store without delete support blanks them.
func (rt *Router) clearOldWebhookSecret(ctx context.Context, name string) {
	ns := store.GitSourceSecretsKey(name)
	for _, k := range []string{gitSourceOldSecretKey, gitSourceOldSecretUntilKey} {
		var err error
		if d, ok := rt.gitSourceSecrets.(gitSecretValueDeleter); ok {
			err = d.DeleteValue(ctx, ns, k)
		} else if has, _ := rt.gitSourceSecrets.Exists(ctx, ns, k); has {
			err = rt.gitSourceSecrets.SetValue(ctx, ns, k, "")
		}
		if err != nil {
			rt.logger.Warn("api: clear old webhook secret failed", slog.String("name", name), slog.String("error", err.Error()))
		}
	}
}

// stageOldWebhookSecret keeps old valid until the grace window ends; a zero window drops it at once.
func (rt *Router) stageOldWebhookSecret(ctx context.Context, name, old string) (time.Time, error) {
	grace := rt.webhookSecretGrace(ctx)
	if grace <= 0 || old == "" {
		rt.clearOldWebhookSecret(ctx, name)
		return time.Time{}, nil
	}
	until := time.Now().Add(grace).UTC()
	ns := store.GitSourceSecretsKey(name)
	if err := rt.gitSourceSecrets.SetValue(ctx, ns, gitSourceOldSecretKey, old); err != nil {
		return time.Time{}, err
	}
	if err := rt.gitSourceSecrets.SetValue(ctx, ns, gitSourceOldSecretUntilKey, until.Format(time.RFC3339)); err != nil {
		rt.clearOldWebhookSecret(ctx, name)
		return time.Time{}, err
	}
	return until, nil
}

// webhookGraceUntil returns the end of a live grace window, or zero. A window found expired is cleared on this read.
func (rt *Router) webhookGraceUntil(ctx context.Context, name string) time.Time {
	if rt.gitSourceSecrets == nil {
		return time.Time{}
	}
	ns := store.GitSourceSecretsKey(name)
	has, err := rt.gitSourceSecrets.Exists(ctx, ns, gitSourceOldSecretUntilKey)
	if err != nil || !has {
		return time.Time{}
	}
	raw, err := rt.gitSourceSecrets.Resolve(ctx, ns, gitSourceOldSecretUntilKey)
	if err != nil {
		return time.Time{}
	}
	until, err := time.Parse(time.RFC3339, raw)
	// A deadline beyond now plus the current grace means the setting was lowered since staging.
	now := time.Now()
	if err != nil || !now.Before(until) || until.After(now.Add(rt.webhookSecretGrace(ctx))) {
		rt.clearOldWebhookSecret(ctx, name)
		return time.Time{}
	}
	return until
}

// liveOldWebhookSecret returns the previous secret while its grace window is open, else "".
func (rt *Router) liveOldWebhookSecret(ctx context.Context, name string) (string, time.Time) {
	until := rt.webhookGraceUntil(ctx, name)
	if until.IsZero() {
		return "", time.Time{}
	}
	old, err := rt.gitSourceSecrets.Resolve(ctx, store.GitSourceSecretsKey(name), gitSourceOldSecretKey)
	if err != nil {
		return "", time.Time{}
	}
	return old, until
}

// verifyWebhookWithGrace tries the current secret first, then the previous one while its window is open.
// usedOld is true only when the previous secret alone verified.
func (rt *Router) verifyWebhookWithGrace(ctx context.Context, name, secret string, body []byte, header http.Header) (ok, usedOld bool, until time.Time) {
	if verifyGitPushWebhookAuth(secret, body, header) {
		return true, false, time.Time{}
	}
	old, until := rt.liveOldWebhookSecret(ctx, name)
	if old == "" {
		return false, false, time.Time{}
	}
	if verifyGitPushWebhookAuth(old, body, header) {
		return true, true, until
	}
	return false, false, time.Time{}
}

// noteOldSecretUsed logs and audits a delivery that only the previous secret verified, so operators see providers not yet updated.
func (rt *Router) noteOldSecretUsed(ctx context.Context, r *http.Request, name string, until time.Time) {
	rt.logger.Warn("api: git push webhook: verified with the previous secret", slog.String("name", name), slog.String("grace_until", until.Format(time.RFC3339)))
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	detail, err := json.Marshal(map[string]string{"app": name, "grace_until": until.Format(time.RFC3339)})
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "git-webhook", ActorName: "git webhook",
		Method: http.MethodPost, Path: r.URL.Path, StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system",
		Action: auditActionWebhookOldSecret, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: old webhook secret audit failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}

// withOldSecretNote appends the delivery log marker to note.
func withOldSecretNote(note string, usedOld bool) string {
	if !usedOld {
		return note
	}
	if note == "" {
		return webhookNoteOldSecret
	}
	return note + "; " + webhookNoteOldSecret
}

func formatGraceUntil(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
