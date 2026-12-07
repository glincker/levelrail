package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const auditActionTokensSweep = "tokens.sweep_revoke" //nolint:gosec // audit action name

// tokenSweepNow is the sweep clock; tests replace it to age tokens without waiting.
var tokenSweepNow = time.Now

type tokenSweepRequest struct {
	UnusedDays int   `json:"unused_days"`
	DryRun     *bool `json:"dry_run"`
	// ConfirmCount must equal the dry run count for a real sweep.
	ConfirmCount *int `json:"confirm_count"`
}

type tokenSweepItem struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

type tokenSweepResponse struct {
	DryRun  bool             `json:"dry_run"`
	Count   int              `json:"count"`
	Revoked int              `json:"revoked"`
	Items   []tokenSweepItem `json:"items"`
}

// sweepTargets picks active, human-owned tokens idle for days (never used counts from creation).
// The caller's own token and platform-minted tokens (no owner) are never picked.
func sweepTargets(all []tokenResource, days int, now time.Time, selfID string) []tokenResource {
	// ref: dbcc52a2d595
	cutoff := now.Add(-time.Duration(days) * hygieneDay)
	out := []tokenResource{}
	for _, t := range all {
		if t.ID == selfID || t.Status != tokenStatusActive || t.OwnerUserID == "" {
			continue
		}
		last := t.CreatedAt
		if t.LastUsedAt != nil && t.LastUsedAt.After(last) {
			last = *t.LastUsedAt
		}
		if last.After(cutoff) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// handleSweepTokens handles POST /api/v1/tokens/sweep. It is session only and root only, so no
// bearer token (agent or otherwise) can revoke others. dry_run defaults to true.
func (rt *Router) handleSweepTokens(w http.ResponseWriter, r *http.Request) {
	if _, bearer := bearerToken(r); bearer {
		writeError(w, http.StatusForbidden, "token sweep needs a signed-in session")
		return
	}
	if !rt.callerIsAdmin(r) {
		writeError(w, http.StatusForbidden, "token sweep needs root ability")
		return
	}
	var req tokenSweepRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.UnusedDays < 1 || req.UnusedDays > maxTokenCleanupDays {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unused_days must be between 1 and %d", maxTokenCleanupDays))
		return
	}
	dry := req.DryRun == nil || *req.DryRun
	callerID, _ := rt.currentSessionUserID(r)
	all, err := rt.libraryListTokens(r.Context(), callerID, true)
	if err != nil {
		rt.internalError(w, "api: token sweep: list failed", err)
		return
	}
	targets := sweepTargets(all, req.UnusedDays, tokenSweepNow(), rt.selfTokenID(r))
	resp := tokenSweepResponse{DryRun: dry, Count: len(targets), Items: make([]tokenSweepItem, 0, len(targets))}
	for _, t := range targets {
		resp.Items = append(resp.Items, tokenSweepItem{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, LastUsedAt: t.LastUsedAt})
	}
	if dry {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if limit := rt.tokenSettingInt(r.Context(), runtimesettings.KeyTokensBulkMax); limit > 0 && len(targets) > limit {
		writeJSON(w, http.StatusBadRequest, runtimeSettingError{Error: fmt.Sprintf("%d tokens match, more than tokens.bulk_max (%d): narrow unused_days", len(targets), limit), Code: errCodeInvalidValue, Field: "unused_days"})
		return
	}
	if req.ConfirmCount == nil || *req.ConfirmCount != len(targets) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("confirm_count must equal the previewed count (%d)", len(targets)))
		return
	}
	for _, t := range targets {
		if err := rt.libraryRevokeToken(r.Context(), t.ID); err != nil {
			rt.internalError(w, "api: token sweep failed", err, slog.String("token_id", t.ID), slog.Int("revoked", resp.Revoked))
			return
		}
		resp.Revoked++
		rt.recordTokenSweepAudit(r, callerID, t.ID, t.Name)
	}
	writeJSON(w, http.StatusOK, resp)
}

// recordTokenSweepAudit writes one row per revoked token with its id and name only.
func (rt *Router) recordTokenSweepAudit(r *http.Request, callerID, id, name string) {
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: token sweep audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, _ := json.Marshal(map[string]string{"id": id, "name": name})
	entry := store.AuditEntry{
		ID: entryID, ActorType: auditActorSession, ActorID: callerID, Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path,
		StatusCode: http.StatusOK, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: auditActionTokensSweep, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: save token sweep audit failed", slog.String("error", err.Error()))
	}
}
