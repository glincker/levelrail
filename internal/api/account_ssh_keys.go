package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditSSHKeyAdded   = "ssh_key.added"
	auditSSHKeyRemoved = "ssh_key.removed"
	maxSSHKeyNameLen   = 64
)

// AccountSSHKeyStore holds account level SSH public keys. *store.DB satisfies it;
// a store without it answers the routes with 501.
type AccountSSHKeyStore interface {
	ListAccountSSHKeys(ctx context.Context) ([]store.AccountSSHKey, error)
	CreateAccountSSHKey(ctx context.Context, k store.AccountSSHKey) (store.AccountSSHKey, error)
	DeleteAccountSSHKey(ctx context.Context, id string) (store.AccountSSHKey, error)
}

func accountSSHKeysOf(s any) AccountSSHKeyStore {
	k, _ := s.(AccountSSHKeyStore)
	return k
}

type addSSHKeyRequest struct {
	Name      string `json:"name"`
	PublicKey string `json:"public_key"`
}

func validSSHKeyName(name string) bool {
	if name == "" || len(name) > maxSSHKeyNameLen {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsControl)
}

// handleListSSHKeys lists the account SSH public keys with their fingerprints.
func (rt *Router) handleListSSHKeys(w http.ResponseWriter, r *http.Request) {
	if rt.accountSSHKeys == nil {
		writeError(w, http.StatusNotImplemented, "ssh keys are not configured on this control plane")
		return
	}
	keys, err := rt.accountSSHKeys.ListAccountSSHKeys(r.Context())
	if err != nil {
		rt.internalError(w, "api: list ssh keys failed", err)
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

// handleAddSSHKey adds an account SSH public key after validating its format. The key text is never logged.
func (rt *Router) handleAddSSHKey(w http.ResponseWriter, r *http.Request) {
	if rt.accountSSHKeys == nil {
		writeError(w, http.StatusNotImplemented, "ssh keys are not configured on this control plane")
		return
	}
	var req addSSHKeyRequest
	if !decodeReq(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if !validSSHKeyName(name) {
		writeError(w, http.StatusBadRequest, "name is required, at most 64 characters, no control characters")
		return
	}
	pub, keyType, fp, err := gitsshkey.ParsePublic(req.PublicKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, actorID, _, _ := rt.currentActor(r)
	k, err := rt.accountSSHKeys.CreateAccountSSHKey(r.Context(), store.AccountSSHKey{
		Name: name, PublicKey: pub, KeyType: keyType, Fingerprint: fp, CreatedBy: actorID,
	})
	if errors.Is(err, store.ErrSSHKeyConflict) {
		writeError(w, http.StatusConflict, "a key with that name or fingerprint already exists")
		return
	}
	if err != nil {
		rt.internalError(w, "api: add ssh key failed", err)
		return
	}
	rt.auditSSHKey(r, auditSSHKeyAdded, k, http.StatusCreated)
	writeJSON(w, http.StatusCreated, k)
}

// handleDeleteSSHKey removes an account SSH public key by id.
func (rt *Router) handleDeleteSSHKey(w http.ResponseWriter, r *http.Request) {
	if rt.accountSSHKeys == nil {
		writeError(w, http.StatusNotImplemented, "ssh keys are not configured on this control plane")
		return
	}
	k, err := rt.accountSSHKeys.DeleteAccountSSHKey(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrSSHKeyNotFound) {
		writeError(w, http.StatusNotFound, "ssh key not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete ssh key failed", err)
		return
	}
	rt.auditSSHKey(r, auditSSHKeyRemoved, k, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// auditSSHKey records name, type and fingerprint only, never the key text.
func (rt *Router) auditSSHKey(r *http.Request, action string, k store.AccountSSHKey, status int) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: generate ssh key audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(map[string]string{"ssh_key_id": k.ID, "name": k.Name, "key_type": k.KeyType, "fingerprint": k.Fingerprint})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save ssh key audit entry failed", slog.String("error", err.Error()))
		return
	}
	rt.emitAuditEvent(entry)
}
