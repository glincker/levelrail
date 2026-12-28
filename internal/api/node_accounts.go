package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/hostactions"
	"github.com/glincker/levelrail/internal/store"
)

const (
	accountActionRemoveKey = "remove_key"
	accountActionLock      = "lock"
	accountActionConfirm   = "confirm"
	accountActionRevert    = "revert"
)

// WithServerAccounts enables login review and removal on this host.
func WithServerAccounts(a *hostactions.Accounts) Option {
	// ref: 645f0eb5530e
	return func(rt *Router) { rt.serverAccounts = a }
}

type serverKeyResource struct {
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Comment     string `json:"comment,omitempty"`
	FirstSeen   string `json:"first_seen,omitempty"`
}

type serverAccountResource struct {
	Name      string              `json:"name"`
	UID       int                 `json:"uid"`
	Shell     string              `json:"shell"`
	Admin     bool                `json:"admin"`
	FirstSeen string              `json:"first_seen,omitempty"`
	Keys      []serverKeyResource `json:"keys"`
}

type accountUndoResource struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Kind     string `json:"kind"`
	Deadline string `json:"deadline"`
}

type serverAccountsResource struct {
	Supported bool                    `json:"supported"`
	Accounts  []serverAccountResource `json:"accounts"`
	Pending   []accountUndoResource   `json:"pending"`
}

type accountActionRequest struct {
	Action      string `json:"action"`
	Username    string `json:"username"`
	Fingerprint string `json:"fingerprint"`
	UndoID      string `json:"undo_id"`
}

func (rt *Router) registerServerAccountRoutes(mux *http.ServeMux) {
	// Logins and authorized key fingerprints of the server; key material is never returned.
	mux.HandleFunc("GET /api/v1/nodes/{id}/accounts", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleListNodeAccounts))
	// Removes a key or locks an account with an automatic revert, or confirms or reverts one.
	mux.HandleFunc("POST /api/v1/nodes/{id}/accounts/actions", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeAccountAction))
}

func (rt *Router) accountsNode(w http.ResponseWriter, r *http.Request) (id string, local, ok bool) {
	id = r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return id, false, false
	} else if err != nil {
		rt.internalError(w, "api: accounts: load node failed", err, slog.String("node_id", id))
		return id, false, false
	}
	return id, rt.serverAccounts != nil && rt.isLocalNode(id), true
}

func (rt *Router) writeNodeAccounts(w http.ResponseWriter, r *http.Request, id string, local bool) {
	res := serverAccountsResource{Supported: local, Accounts: []serverAccountResource{}, Pending: []accountUndoResource{}}
	if local {
		list, err := rt.serverAccounts.List(r.Context(), id)
		if err != nil {
			rt.internalError(w, "api: accounts: list failed", err, slog.String("node_id", id))
			return
		}
		for _, a := range list {
			item := serverAccountResource{Name: a.Name, UID: a.UID, Shell: a.Shell, Admin: a.Admin, FirstSeen: a.FirstSeen, Keys: []serverKeyResource{}}
			for _, k := range a.Keys {
				item.Keys = append(item.Keys, serverKeyResource{Fingerprint: k.Fingerprint, Type: k.Type, Comment: k.Comment, FirstSeen: k.FirstSeen})
			}
			res.Accounts = append(res.Accounts, item)
		}
		undos, err := rt.serverAccounts.Store.ListAccountUndos(r.Context())
		if err != nil {
			rt.internalError(w, "api: accounts: list pending failed", err)
			return
		}
		for _, u := range undos {
			if u.NodeID == id {
				res.Pending = append(res.Pending, accountUndoResource{ID: u.ID, Username: u.Username, Kind: u.Kind, Deadline: u.Deadline})
			}
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleListNodeAccounts(w http.ResponseWriter, r *http.Request) {
	if id, local, ok := rt.accountsNode(w, r); ok {
		rt.writeNodeAccounts(w, r, id, local)
	}
}

func (rt *Router) handleNodeAccountAction(w http.ResponseWriter, r *http.Request) {
	id, local, ok := rt.accountsNode(w, r)
	if !ok {
		return
	}
	if !local {
		writeError(w, http.StatusNotImplemented, "login actions work on the control plane server only")
		return
	}
	req, ok := decodeJSON[accountActionRequest](w, r, 1<<10)
	if !ok {
		return
	}
	removes := req.Action == accountActionRemoveKey || req.Action == accountActionLock
	if !rt.requireHubStepUp(w, r, hostStepUpID, removes, "removes a way to log in to the server") {
		return
	}
	var err error
	switch req.Action {
	case accountActionRemoveKey:
		_, err = rt.serverAccounts.RemoveKey(r.Context(), id, req.Username, req.Fingerprint)
	case accountActionLock:
		_, err = rt.serverAccounts.Lock(r.Context(), id, req.Username)
	case accountActionConfirm:
		err = rt.serverAccounts.Confirm(r.Context(), req.UndoID)
	case accountActionRevert:
		err = rt.serverAccounts.Revert(r.Context(), req.UndoID)
	default:
		writeError(w, http.StatusBadRequest, "action must be remove_key, lock, confirm or revert")
		return
	}
	switch {
	case errors.Is(err, hostactions.ErrNoSuchAccount), errors.Is(err, hostactions.ErrNoSuchKey), errors.Is(err, hostactions.ErrNoUndo):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, hostactions.ErrRootLock), errors.Is(err, hostactions.ErrExpiryUnknown), errors.Is(err, hostactions.ErrLastKey):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		rt.internalError(w, "api: accounts: action failed", err, slog.String("action", req.Action))
	default:
		rt.writeNodeAccounts(w, r, id, local)
	}
}
