package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

const auditActionTokenConfirm = "token.confirm_set" //nolint:gosec // audit action name

// tokenConfirmStore keeps which tokens need a person to confirm destructive actions. *store.DB satisfies it.
type tokenConfirmStore interface {
	SetAPITokenConfirm(ctx context.Context, tokenID string, required bool) error
	GetAPITokenConfirm(ctx context.Context, tokenID string) (bool, error)
	ListAPITokenConfirm(ctx context.Context) (map[string]bool, error)
}

func (rt *Router) tokenConfirmDB() tokenConfirmStore {
	// ref: 928859359249
	s, _ := rt.tokens.(tokenConfirmStore)
	return s
}

func (rt *Router) listTokenConfirm(ctx context.Context) (map[string]bool, error) {
	s := rt.tokenConfirmDB()
	if s == nil {
		return nil, nil
	}
	m, err := s.ListAPITokenConfirm(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: list tokens: confirm: %w", err)
	}
	return m, nil
}

// copyTokenConfirm keeps the requirement across rotation, or rotating would lift it.
func (rt *Router) copyTokenConfirm(ctx context.Context, fromID, toID string) error {
	s := rt.tokenConfirmDB()
	if s == nil {
		return nil
	}
	required, err := s.GetAPITokenConfirm(ctx, fromID)
	if err != nil {
		return fmt.Errorf("read token confirm: %w", err)
	}
	if !required {
		return nil
	}
	if err := s.SetAPITokenConfirm(ctx, toID, true); err != nil {
		return fmt.Errorf("copy token confirm: %w", err)
	}
	return nil
}

type setTokenConfirmRequest struct {
	ConfirmDestructive bool `json:"confirm_destructive"`
}

// handleSetTokenConfirm turns confirmation of destructive actions on or off for a token.
// handleSetTokenConfirm handles PUT /api/v1/auth/tokens/{id}/confirm. Session only like every
// token change, so an agent cannot lift its own requirement. The caller must own the token or hold root.
func (rt *Router) handleSetTokenConfirm(w http.ResponseWriter, r *http.Request) {
	var req setTokenConfirmRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	id := r.PathValue("id")
	callerID, _ := rt.currentSessionUserID(r)
	rec, err := rt.tokens.GetAPITokenByID(r.Context(), id)
	if err == nil && (rec.RevokedAt != nil || (!rt.callerIsAdmin(r) && rec.OwnerUserID != callerID)) {
		err = store.ErrAPITokenNotFound
	}
	if errors.Is(err, store.ErrAPITokenNotFound) {
		writeError(w, http.StatusNotFound, "token not found")
		return
	}
	s := rt.tokenConfirmDB()
	if err == nil && s == nil {
		err = errors.New("store lacks token confirm")
	}
	if err == nil {
		err = s.SetAPITokenConfirm(r.Context(), id, req.ConfirmDestructive)
	}
	if err != nil {
		rt.internalError(w, "api: set token confirm failed", err, slog.String("token_id", id))
		return
	}
	rt.saveActionAudit(r.Context(), r, auditActionTokenConfirm, auditActorSession, callerID, http.StatusOK,
		map[string]any{"token_id": id, "confirm_destructive": req.ConfirmDestructive})
	writeJSON(w, http.StatusOK, req)
}
