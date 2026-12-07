package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/sshprovision"
	"github.com/glincker/levelrail/internal/store"
)

// stepUpSSHHostKeyApp scopes the step-up grant so accepting a host key does not unlock other sensitive actions.
const stepUpSSHHostKeyApp = "ssh-host-key-accept"

// sshHostKeyStore is the optional persistence behind host key alerts, implemented by *store.DB.
type sshHostKeyStore interface {
	RecordSSHHostKeyMismatch(ctx context.Context, provisionID, fingerprint, keyType string, seenAt time.Time) error
	GetSSHHostKeyStateByNode(ctx context.Context, nodeID string) (store.SSHHostKeyState, error)
	GetSSHHostKeyStateByProvision(ctx context.Context, provisionID string) (store.SSHHostKeyState, error)
	ListSSHHostKeyPendingUnenrolled(ctx context.Context) ([]store.SSHHostKeyState, error)
	ListSSHHostKeyPending(ctx context.Context) (map[string]store.SSHHostKeyState, error)
	AcceptSSHPendingHostKey(ctx context.Context, provisionID, confirmed string) (string, error)
}

func (rt *Router) sshHostKeys() (sshHostKeyStore, bool) {
	// ref: 82988996c569
	s, ok := rt.sshProvisions.(sshHostKeyStore)
	return s, ok
}

// nodeSSHHostKeyResource is the host key status of an SSH provisioned node.
type nodeSSHHostKeyResource struct {
	NodeID        string     `json:"node_id,omitempty"`
	ProvisionID   string     `json:"provision_id,omitempty"`
	Pinned        string     `json:"pinned"`
	Pending       string     `json:"pending,omitempty"`
	PendingType   string     `json:"pending_type,omitempty"`
	PendingSeenAt *time.Time `json:"pending_seen_at,omitempty"`
	Mismatch      bool       `json:"mismatch"`
}

func toNodeSSHHostKeyResource(nodeID string, s store.SSHHostKeyState) nodeSSHHostKeyResource {
	out := nodeSSHHostKeyResource{NodeID: nodeID, ProvisionID: s.ProvisionID, Pinned: s.Pinned, Pending: s.PendingFingerprint, PendingType: s.PendingType, Mismatch: s.PendingFingerprint != ""}
	if out.Mismatch && !s.PendingSeenAt.IsZero() {
		t := s.PendingSeenAt
		out.PendingSeenAt = &t
	}
	return out
}

// recordSSHHostKeyMismatch parks the key a server offered in place of the pin.
// It never trusts it: only an explicit accept replaces the pin.
func (rt *Router) recordSSHHostKeyMismatch(ctx context.Context, provisionID string, cause error) {
	var mm *sshprovision.HostKeyMismatchError
	if !errors.As(cause, &mm) || len(mm.Observed) == 0 {
		return
	}
	hs, ok := rt.sshHostKeys()
	if !ok {
		return
	}
	k := mm.Observed[0]
	if err := hs.RecordSSHHostKeyMismatch(ctx, provisionID, k.Fingerprint, k.Type, time.Now()); err != nil {
		rt.logger.Warn("api: record ssh host key mismatch failed", slog.String("provision_id", provisionID), slog.String("error", err.Error()))
		return
	}
	rt.logger.Warn("api: ssh host key changed, connection refused", slog.String("provision_id", provisionID), slog.String("expected", mm.Expected), slog.String("offered", k.Fingerprint))
}

// handleGetNodeSSHHostKey returns the pinned ssh host key of a node and any changed key waiting for an accept.
func (rt *Router) handleGetNodeSSHHostKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	hs, ok := rt.sshHostKeys()
	if !ok {
		writeError(w, http.StatusNotFound, "this node has no pinned ssh host key")
		return
	}
	st, err := hs.GetSSHHostKeyStateByNode(r.Context(), id)
	if errors.Is(err, store.ErrSSHNodeProvisionNotFound) {
		writeError(w, http.StatusNotFound, "this node has no pinned ssh host key")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get ssh host key state failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, toNodeSSHHostKeyResource(id, st))
}

type acceptSSHHostKeyRequest struct {
	Fingerprint string       `json:"fingerprint"`
	StepUp      *stepUpProof `json:"step_up,omitempty"`
}

// handleAcceptNodeSSHHostKey replaces the pinned ssh host key with the pending one after a step-up.
// The caller must confirm the exact pending fingerprint.
func (rt *Router) handleAcceptNodeSSHHostKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rt.acceptSSHHostKey(w, r, id, func(hs sshHostKeyStore) (store.SSHHostKeyState, error) {
		return hs.GetSSHHostKeyStateByNode(r.Context(), id)
	})
}

// handleAcceptSSHProvisionHostKey accepts the pending host key of a provision by its id, for installs that never enrolled a node.
func (rt *Router) handleAcceptSSHProvisionHostKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rt.acceptSSHHostKey(w, r, id, func(hs sshHostKeyStore) (store.SSHHostKeyState, error) {
		return hs.GetSSHHostKeyStateByProvision(r.Context(), id)
	})
}

// handleGetSSHProvisionHostKey returns the pinned and pending host key of one ssh provision.
func (rt *Router) handleGetSSHProvisionHostKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	hs, ok := rt.sshHostKeys()
	if !ok {
		writeError(w, http.StatusNotFound, "this provision has no pinned ssh host key")
		return
	}
	st, err := hs.GetSSHHostKeyStateByProvision(r.Context(), id)
	if errors.Is(err, store.ErrSSHNodeProvisionNotFound) {
		writeError(w, http.StatusNotFound, "this provision has no pinned ssh host key")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get ssh provision host key state failed", err, slog.String("provision_id", id))
		return
	}
	writeJSON(w, http.StatusOK, toNodeSSHHostKeyResource("", st))
}

func (rt *Router) acceptSSHHostKey(w http.ResponseWriter, r *http.Request, id string, load func(sshHostKeyStore) (store.SSHHostKeyState, error)) {
	hs, ok := rt.sshHostKeys()
	if !ok {
		writeError(w, http.StatusNotFound, "no pinned ssh host key")
		return
	}
	var req acceptSSHHostKeyRequest
	if !decodeReqLimit(w, r, &req, stepUpBodyLimit) {
		return
	}
	fp, valid := sshprovision.NormalizeFingerprint(req.Fingerprint)
	if !valid {
		writeError(w, http.StatusBadRequest, "fingerprint must be SHA256:... as shown in the alert")
		return
	}
	st, err := load(hs)
	if errors.Is(err, store.ErrSSHNodeProvisionNotFound) {
		writeError(w, http.StatusNotFound, "no pinned ssh host key")
		return
	}
	if err != nil {
		rt.internalError(w, "api: accept ssh host key: read state failed", err, slog.String("id", id))
		return
	}
	if st.PendingFingerprint == "" {
		writeError(w, http.StatusConflict, "no changed host key is waiting")
		return
	}
	if st.PendingFingerprint != fp {
		writeError(w, http.StatusConflict, "the fingerprint does not match the pending host key, check the alert again")
		return
	}
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, stepUpSSHHostKeyApp, "trust a changed ssh host key", "trusting a changed ssh host key"); !ok {
		return
	}
	old, err := hs.AcceptSSHPendingHostKey(r.Context(), st.ProvisionID, fp)
	if errors.Is(err, store.ErrSSHHostKeyNotPending) {
		writeError(w, http.StatusConflict, "the pending host key changed, check the alert again")
		return
	}
	if err != nil {
		rt.internalError(w, "api: accept ssh host key failed", err, slog.String("id", id))
		return
	}
	rt.auditSSHHostKeyAccepted(r, id, old, fp)
	rt.logger.Warn("api: ssh host key accepted", slog.String("id", id), slog.String("old", old), slog.String("new", fp))
	writeJSON(w, http.StatusOK, nodeSSHHostKeyResource{NodeID: id, ProvisionID: st.ProvisionID, Pinned: fp})
}

// sshProvisionHostKeyAttentionItems lists changed host keys on provisions that never enrolled a node, root only.
func (rt *Router) sshProvisionHostKeyAttentionItems(r *http.Request, abilities []string) []attention.Item {
	hs, ok := rt.sshHostKeys()
	if !ok || !hasAbility(abilities, AbilityRoot) {
		return nil
	}
	states, err := hs.ListSSHHostKeyPendingUnenrolled(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list provision host keys failed", slog.String("error", err.Error()))
		return nil
	}
	items := make([]attention.Item, 0, len(states))
	for _, s := range states {
		items = append(items, attention.ProvisionHostKeyItem(s.ProvisionID, s.Name, s.Pinned, s.PendingFingerprint))
	}
	return items
}

func (rt *Router) auditSSHHostKeyAccepted(r *http.Request, nodeID, oldFP, newFP string) {
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: ssh host key audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, _ := json.Marshal(map[string]string{"node_id": nodeID, "old_fingerprint": oldFP, "new_fingerprint": newFP})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     store.AuditActionSSHHostKeyAccepted, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: ssh host key audit save failed", slog.String("error", err.Error()), slog.String("node_id", nodeID))
	}
}
