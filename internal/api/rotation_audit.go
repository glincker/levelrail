package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Audit actions for root key rotations. Rows carry the actor, route and
// outcome only, never key material or key file paths.
const (
	auditActionMasterKeyRotate     = "master_key.rotate"
	auditActionMasterKeyDryRun     = "master_key.rotate_dry_run"
	auditActionEncryptionKeyRotate = "encryption_key.rotate"
	auditActionMeshKeyRotate       = "node.mesh_key.rotate"
	auditActionPipelineOIDCRotate  = "pipeline_oidc_key.rotate"
	auditActionSCIMTokenRotate     = "scim_token.rotate" //nolint:gosec // action name, not a credential

	auditActionFunctionKVRotate   = "function_kv.token.rotate"         //nolint:gosec // action name, not a credential
	auditActionGitWebhookRotate   = "git_source.webhook_secret.rotate" //nolint:gosec // action name, not a credential
	auditActionImageHookRotate    = "image_update.webhook.rotate"
	auditActionModelAPIKeyRotate  = "model.api_key.rotate" //nolint:gosec // action name, not a credential
	auditActionModelKeyRotate     = "model.key.rotate"     //nolint:gosec // action name, not a credential
	auditActionHeartbeatRotate    = "monitor.heartbeat.rotate"
	auditActionPipelineHookRotate = "pipeline.webhook.rotate"
	auditActionStatusHookRotate   = "status_page.webhook.rotate"
	auditActionVitalsKeyRotate    = "vitals.key.rotate" //nolint:gosec // action name, not a credential
)

// statusCapture remembers the status a handler wrote so the audit row can
// carry it without changing any response.
type statusCapture struct {
	http.ResponseWriter
	status int
}

func (s *statusCapture) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusCapture) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusCapture) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// auditRotationScope returns a writer that records the status and a func
// that writes the row, to be deferred at the top of a rotate handler.
func (rt *Router) auditRotationScope(w http.ResponseWriter, r *http.Request, action, targetID string) (http.ResponseWriter, func()) {
	sc := &statusCapture{ResponseWriter: w}
	return sc, func() {
		status := sc.status
		if status == 0 {
			status = http.StatusOK
		}
		rt.auditKeyRotation(r, action, targetID, status)
	}
}

// auditKeyRotation records one rotation attempt. A failed audit write is
// logged and never fails the request that already did the rotation.
func (rt *Router) auditKeyRotation(r *http.Request, action, targetID string, status int) {
	// ref: 848f16c6c6e8
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	outcome := "ok"
	if status >= http.StatusBadRequest {
		outcome = "failed"
	}
	detail, _ := json.Marshal(map[string]string{"outcome": outcome, "target": targetID})
	entry := store.AuditEntry{
		ID: id, Ability: action, Method: r.Method, Path: auditRequestPath(r.URL.Path), StatusCode: status,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.UserAgent()),
		Action: action, RemoteAddr: clientIP(r), Detail: string(detail),
	}
	if t, aid, name, ok := rt.currentActor(r); ok {
		entry.ActorType, entry.ActorID, entry.ActorName = t, aid, name
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save key rotation audit entry failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}
