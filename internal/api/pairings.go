package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// pairingAdmin is the optional store surface behind the pairing list; *store.DB satisfies it.
type pairingAdmin interface {
	ListActivePairings(ctx context.Context, now time.Time) ([]store.PendingPairing, error)
	RevokePairing(ctx context.Context, kind, id string, now time.Time) (bool, error)
}

// pairingResource never carries the code or token, only who made it and when it ends.
type pairingResource struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// pairingMaxTTL is the live cap every pairing flow applies to codes minted from now on.
func (rt *Router) pairingMaxTTL(ctx context.Context) time.Duration {
	// ref: 86b27c81e2aa
	return rt.runtimeSettings.PairingMaxTTL(ctx)
}

// handleListPairings lists pending CLI, mobile and node codes without their secrets.
func (rt *Router) handleListPairings(w http.ResponseWriter, r *http.Request) {
	adm, ok := rt.apps.(pairingAdmin)
	if !ok {
		writeError(w, http.StatusNotImplemented, "pairing management is not available")
		return
	}
	rows, err := adm.ListActivePairings(r.Context(), time.Now())
	if err != nil {
		rt.internalError(w, "api: list pairings failed", err)
		return
	}
	out := make([]pairingResource, 0, len(rows))
	for _, p := range rows {
		out = append(out, pairingResource{Kind: p.Kind, ID: p.ID, CreatedBy: p.CreatedBy, CreatedAt: p.CreatedAt, ExpiresAt: p.ExpiresAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleRevokePairing closes one pending code so it can no longer be redeemed.
func (rt *Router) handleRevokePairing(w http.ResponseWriter, r *http.Request) {
	adm, ok := rt.apps.(pairingAdmin)
	if !ok {
		writeError(w, http.StatusNotImplemented, "pairing management is not available")
		return
	}
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if !slices.Contains([]string{store.PairingKindCLI, store.PairingKindMobile, store.PairingKindNode}, kind) {
		writeError(w, http.StatusBadRequest, "kind must be cli, mobile or node")
		return
	}
	closed, err := adm.RevokePairing(r.Context(), kind, id, time.Now())
	if err != nil {
		rt.internalError(w, "api: revoke pairing failed", err)
		return
	}
	if !closed {
		writeError(w, http.StatusNotFound, "no pending pairing with that kind and id")
		return
	}
	pt, actorID, _, _ := rt.callerPrincipal(r)
	rt.recordMobileAuditAs(r, store.AuditActionPairingRevoked, auditActorType(pt), actorID, AbilityRoot, kind+"/"+id, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}
