package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

type scanExceptionResource struct {
	ID        string    `json:"id"`
	VulnID    string    `json:"vuln_id"`
	Owner     string    `json:"owner"`
	Reason    string    `json:"reason"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by,omitempty"`
}

type scanExceptionList struct {
	Exceptions []scanExceptionResource `json:"exceptions"`
	MaxDays    int                     `json:"max_days"`
}

type scanExceptionRequest struct {
	VulnID    string    `json:"vuln_id"`
	Owner     string    `json:"owner"`
	Reason    string    `json:"reason"`
	ExpiresAt time.Time `json:"expires_at"`
}

func toScanException(e supplychain.Exception) scanExceptionResource {
	return scanExceptionResource{
		ID: e.ID, VulnID: e.VulnID, Owner: e.Owner, Reason: e.Reason, ExpiresAt: e.ExpiresAt.UTC(),
		Expired: e.Expired(time.Now()), CreatedAt: e.CreatedAt.UTC(), CreatedBy: e.CreatedBy,
	}
}

// handleListScanExceptions handles GET /api/v1/apps/{name}/supply-chain/exceptions.
func (rt *Router) handleListScanExceptions(w http.ResponseWriter, r *http.Request) {
	if !rt.supplyChainReady(w, r) {
		return
	}
	app := r.PathValue("name")
	list, err := rt.supplyChain.Exceptions(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: list scan exceptions failed", err)
		return
	}
	out := scanExceptionList{Exceptions: make([]scanExceptionResource, 0, len(list)), MaxDays: rt.supplyChain.ExceptionMaxDays(r.Context())}
	for _, e := range list {
		out.Exceptions = append(out.Exceptions, toScanException(e))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateScanException handles POST /api/v1/apps/{name}/supply-chain/exceptions.
func (rt *Router) handleCreateScanException(w http.ResponseWriter, r *http.Request) {
	if !rt.supplyChainReady(w, r) {
		return
	}
	req, ok := decodeJSON[scanExceptionRequest](w, r, supplyChainBodyLimit)
	if !ok {
		return
	}
	app := r.PathValue("name")
	e, err := rt.supplyChain.CreateException(r.Context(), app, supplychain.ExceptionInput{VulnID: req.VulnID, Owner: req.Owner, Reason: req.Reason, ExpiresAt: req.ExpiresAt}, rt.actorForRequest(r))
	if err != nil {
		rt.writeSupplyChainError(w, err, "api: save scan exception failed", app)
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: app, Kind: store.AppEventScanExceptionAdded, Title: "Scan exception added: " + e.VulnID, Detail: "owner " + e.Owner + ", until " + e.ExpiresAt.UTC().Format(time.RFC3339) + ": " + e.Reason})
	writeJSON(w, http.StatusCreated, toScanException(e))
}

// handleDeleteScanException handles DELETE /api/v1/apps/{name}/supply-chain/exceptions/{id}.
func (rt *Router) handleDeleteScanException(w http.ResponseWriter, r *http.Request) {
	if !rt.supplyChainReady(w, r) {
		return
	}
	app := r.PathValue("name")
	e, ok, err := rt.supplyChain.DeleteException(r.Context(), app, r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: delete scan exception failed", err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no such exception")
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: app, Kind: store.AppEventScanExceptionRemoved, Title: "Scan exception removed: " + e.VulnID, Detail: "owner " + e.Owner})
	w.WriteHeader(http.StatusNoContent)
}
