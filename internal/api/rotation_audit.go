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
	auditActionEncryptionKeyRotate = "encryption_key.rotate"
	auditActionMeshKeyRotate       = "node.mesh_key.rotate"
	auditActionPipelineOIDCRotate  = "pipeline_oidc_key.rotate"
	auditActionSCIMTokenRotate     = "scim_token.rotate" //nolint:gosec // action name, not a credential
)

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
