package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	coreapi "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/link"
	"github.com/glincker/levelrail/internal/store"
)

const (
	serverLinksStepUpApp = "server-links"
	serverLinkReasonMax  = 200

	errCodeLinkingUnavailable = "linking_unavailable"
	errCodeLinkState          = "link_state"
	errCodeLinkExpired        = "link_pairing_expired"
	errCodeLinkNotReady       = "link_pairing_not_ready"
	errCodeLinkPhrase         = "link_phrase_mismatch"
	errCodeLinkInvitation     = "link_invitation_refused"
)

// SetServerLinks installs linking and what a peer may read. Without it the routes answer that linking is unavailable.
func (rt *Router) SetServerLinks(c *link.Connector) {
	if c != nil && c.Status == nil {
		c.Status = peerStatusSource(c.Service.DB)
	}
	rt.serverLinks = c
}

// syncServerLinks applies a changed emergency lock to the link process now instead of at the next tick.
func (rt *Router) syncServerLinks(ctx context.Context) {
	// ref: e452656ad607
	if rt.serverLinks == nil {
		return
	}
	if _, err := rt.serverLinks.Sync(ctx); err != nil {
		rt.logger.Warn("api: apply emergency lock to server links failed, linking stays off", "error", err.Error())
	}
}

type serverLinkGrant struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Mode   string `json:"mode,omitempty"`
}

type serverLinkResource struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Role             string            `json:"role"`
	Address          string            `json:"address,omitempty"`
	State            string            `json:"state"`
	StateReason      string            `json:"state_reason,omitempty"`
	PeerName         string            `json:"peer_name,omitempty"`
	PeerFingerprint  string            `json:"peer_fingerprint,omitempty"`
	Grants           []serverLinkGrant `json:"grants"`
	PairingExpiresAt *time.Time        `json:"pairing_expires_at,omitempty"`
	LocalConfirmedAt *time.Time        `json:"local_confirmed_at,omitempty"`
	PeerConfirmedAt  *time.Time        `json:"peer_confirmed_at,omitempty"`
	CreatedBy        string            `json:"created_by"`
	CreatedAt        time.Time         `json:"created_at"`
	LastSeenAt       *time.Time        `json:"last_seen_at,omitempty"`
	// Connection is set for an active link.
	Connection *serverLinkConnection `json:"connection,omitempty"`
	// PeerNoticePending is true for a revoked link whose other server was away and is told when it returns.
	PeerNoticePending bool `json:"peer_notice_pending,omitempty"`
}

type serverLinksResponse struct {
	Available       bool                 `json:"available"`
	Reason          string               `json:"reason,omitempty"`
	EmergencyLocked bool                 `json:"emergency_locked"`
	Links           []serverLinkResource `json:"links"`
}

// serverLinkPairing is what both admins compare. The name is a claim by the other server.
type serverLinkPairing struct {
	Phrase          string `json:"phrase"`
	PeerName        string `json:"peer_name"`
	PeerFingerprint string `json:"peer_fingerprint"`
}

type serverLinkInvitationResponse struct {
	Link serverLinkResource `json:"link"`
	// Invitation is shown once and never stored.
	Invitation string `json:"invitation"`
}

type serverLinkAcceptResponse struct {
	Link    serverLinkResource `json:"link"`
	Pairing serverLinkPairing  `json:"pairing"`
}

type serverLinkInviteRequest struct {
	Name    string       `json:"name"`
	Address string       `json:"address"`
	StepUp  *stepUpProof `json:"step_up,omitempty"`
}

type serverLinkAcceptRequest struct {
	Name       string       `json:"name"`
	Invitation string       `json:"invitation"`
	StepUp     *stepUpProof `json:"step_up,omitempty"`
}

type serverLinkConfirmRequest struct {
	Phrase string            `json:"phrase"`
	Grants []serverLinkGrant `json:"grants"`
	StepUp *stepUpProof      `json:"step_up,omitempty"`
}

type serverLinkGrantsRequest struct {
	// Grants is a pointer so a forgotten field cannot clear every grant.
	Grants *[]serverLinkGrant `json:"grants"`
	StepUp *stepUpProof       `json:"step_up,omitempty"`
}

type serverLinkSuspendRequest struct {
	Reason string `json:"reason"`
}

type serverLinkStepUpRequest struct {
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

func linkTimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func toStoreGrants(in []serverLinkGrant) []store.LinkGrant {
	out := make([]store.LinkGrant, 0, len(in))
	for _, g := range in {
		out = append(out, store.LinkGrant{Kind: g.Kind, Target: g.Target, Mode: g.Mode})
	}
	return out
}

func (rt *Router) serverLinkResource(ctx context.Context, l store.Link) (serverLinkResource, error) {
	out := serverLinkResource{
		ID: l.ID, Name: l.Name, Role: l.Role, Address: l.Address, State: l.State, StateReason: l.StateReason,
		PeerName: l.PeerName, PeerFingerprint: l.PeerKeyHash, Grants: []serverLinkGrant{},
		LocalConfirmedAt: linkTimePtr(l.LocalConfirmedAt), PeerConfirmedAt: linkTimePtr(l.PeerConfirmedAt),
		CreatedBy: l.CreatedBy, CreatedAt: l.CreatedAt, LastSeenAt: linkTimePtr(l.LastSeenAt),
	}
	if l.State == store.LinkPending {
		out.PairingExpiresAt = linkTimePtr(l.PairExpiresAt)
	}
	switch l.State {
	case store.LinkActive:
		c := rt.serverLinks.Connection(l.ID)
		out.Connection = &serverLinkConnection{Connected: c.Connected, Since: linkTimePtr(c.Since), Detail: c.Detail}
	case store.LinkRevoked:
		waiting, err := rt.serverLinks.Service.NoticePending(ctx, l.ID)
		if err != nil {
			return out, err
		}
		out.PeerNoticePending = waiting
	}
	grants, err := rt.serverLinks.Service.DB.ListLinkGrants(ctx, l.ID)
	if err != nil {
		return out, err
	}
	for _, g := range grants {
		out.Grants = append(out.Grants, serverLinkGrant{Kind: g.Kind, Target: g.Target, Mode: g.Mode})
	}
	return out, nil
}

// linkingReady writes the 503 when this server was started without linking.
func (rt *Router) linkingReady(w http.ResponseWriter) bool {
	if rt.serverLinks == nil {
		writeCodedError(w, http.StatusServiceUnavailable, errCodeLinkingUnavailable, "linking is unavailable on this server")
		return false
	}
	return true
}

// linkChange runs the checks shared by every action that can add access: body, step-up and whether linking is wired.
func (rt *Router) linkChange(w http.ResponseWriter, r *http.Request, req any, proof func() *stepUpProof, doing string) (link.Actor, bool) {
	if err := decodeJSONBody(r, req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return link.Actor{}, false
	}
	userID, ok := rt.stepUpOwner(w, r, proof(), serverLinksStepUpApp, doing, "linking servers")
	if !ok || !rt.linkingReady(w) {
		return link.Actor{}, false
	}
	who := rt.accessActor(r)
	actor := rt.linkActor(r, who.kind, who.id, who.name)
	// A token acts as itself; the user whose step-up it used stays on the row.
	if who.id != userID {
		actor.OwnerID = userID
	}
	return actor, true
}

func (rt *Router) linkActor(r *http.Request, kind, id, name string) link.Actor {
	return link.Actor{Type: kind, ID: id, Name: name, RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent"))}
}

// linkLocked refuses with a message about links; the lock also stops the link process and every peer request.
func (rt *Router) linkLocked(w http.ResponseWriter, r *http.Request) bool {
	if !rt.emergencyLockedNow(r.Context()) {
		return false
	}
	writeLinkLocked(w)
	return true
}

func writeLinkLocked(w http.ResponseWriter) {
	writeCodedError(w, http.StatusLocked, errCodeEmergencyLocked, "server links are locked by the emergency lock; links can still be reduced, suspended and revoked")
}

// writeLinkError maps service and engine errors. Engine text is never passed on, only its code decides.
func (rt *Router) writeLinkError(w http.ResponseWriter, doing string, err error) {
	var ce *coreapi.LinkError
	switch {
	case errors.Is(err, store.ErrLinkNotFound):
		writeError(w, http.StatusNotFound, "link not found")
	case errors.Is(err, store.ErrLinkEmergencyLocked):
		writeLinkLocked(w)
	case errors.Is(err, link.ErrNoMasterKey):
		writeCodedError(w, http.StatusServiceUnavailable, errCodeMasterKeyMissing, link.ErrNoMasterKey.Error())
	case errors.Is(err, link.ErrUnavailable):
		msg := err.Error()
		if i := strings.Index(msg, link.ErrUnavailable.Error()); i > 0 {
			msg = msg[i:]
		}
		writeCodedError(w, http.StatusServiceUnavailable, errCodeLinkingUnavailable, msg)
	case errors.Is(err, link.ErrInvalidGrant), errors.Is(err, link.ErrInvalidName):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrLinkGrantTarget):
		writeError(w, http.StatusBadRequest, "a project or app in the grants does not exist")
	case errors.Is(err, store.ErrLinkWiden):
		writeCodedError(w, http.StatusConflict, errCodeLinkingUnavailable, "access can only be reduced while linking is unavailable")
	case errors.Is(err, store.ErrLinkPairingExpired):
		writeCodedError(w, http.StatusConflict, errCodeLinkExpired, "the invitation has expired, create a new one")
	case errors.Is(err, store.ErrLinkState):
		writeCodedError(w, http.StatusConflict, errCodeLinkState, "the state of this link does not allow that")
	case errors.Is(err, store.ErrLinkPeerKeyUsed):
		writeCodedError(w, http.StatusConflict, errCodeLinkInvitation, "the other server used a key from an earlier link, create a new invitation")
	case errors.As(err, &ce):
		writeEngineLinkError(w, ce.Code)
	default:
		rt.internalError(w, "api: "+doing+" failed", err)
	}
}

func writeEngineLinkError(w http.ResponseWriter, code string) {
	switch code {
	case coreapi.LinkCodeExpired:
		writeCodedError(w, http.StatusConflict, errCodeLinkExpired, "the invitation has expired, create a new one")
	case coreapi.LinkCodeBusy, coreapi.LinkCodeUnavailable:
		writeCodedError(w, http.StatusServiceUnavailable, errCodeLinkingUnavailable, "the link process or the other server is not reachable right now, try again")
	case coreapi.LinkCodeInvalid, coreapi.LinkCodeRefused, coreapi.LinkCodeDuplicate, coreapi.LinkCodeTooLarge, coreapi.LinkCodeConflict:
		writeCodedError(w, http.StatusBadRequest, errCodeLinkInvitation, "the pairing was refused; check the invitation and its address, or create a new one")
	default:
		writeCodedError(w, http.StatusBadGateway, errCodeLinkingUnavailable, "the link process failed, see the server log")
	}
}

func (rt *Router) writeServerLink(w http.ResponseWriter, r *http.Request, id string) {
	l, err := rt.serverLinks.Service.DB.GetLink(r.Context(), id)
	if err != nil {
		rt.writeLinkError(w, "read server link", err)
		return
	}
	out, err := rt.serverLinkResource(r.Context(), l)
	if err != nil {
		rt.writeLinkError(w, "read server link", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleListServerLinks handles GET /api/v1/server-links. It answers without an engine too, with the reason.
func (rt *Router) handleListServerLinks(w http.ResponseWriter, r *http.Request) {
	out := serverLinksResponse{Reason: "linking is unavailable on this server", EmergencyLocked: rt.emergencyLockedNow(r.Context()), Links: []serverLinkResource{}}
	if rt.serverLinks == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	a := rt.serverLinks.Service.Availability(r.Context())
	out.Available, out.Reason = a.Available, a.Reason
	if out.EmergencyLocked {
		out.Available, out.Reason = false, "the emergency lock is on"
	}
	links, err := rt.serverLinks.Service.DB.ListLinks(r.Context())
	if err != nil {
		rt.internalError(w, "api: list server links failed", err)
		return
	}
	for _, l := range links {
		res, err := rt.serverLinkResource(r.Context(), l)
		if err != nil {
			rt.internalError(w, "api: list server link grants failed", err)
			return
		}
		out.Links = append(out.Links, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetServerLink handles GET /api/v1/server-links/{id}.
func (rt *Router) handleGetServerLink(w http.ResponseWriter, r *http.Request) {
	if rt.linkingReady(w) {
		rt.writeServerLink(w, r, r.PathValue("id"))
	}
}

// currentPairing returns the phrase of a pending link, only for the peer key that is stored.
func (rt *Router) currentPairing(w http.ResponseWriter, r *http.Request, id string) (link.Pairing, bool) {
	l, err := rt.serverLinks.Service.DB.GetLink(r.Context(), id)
	if err != nil {
		rt.writeLinkError(w, "read server link", err)
		return link.Pairing{}, false
	}
	p, ok := rt.serverLinks.Pairing(id)
	switch {
	case l.State != store.LinkPending:
		rt.writeLinkError(w, "read pairing", store.ErrLinkState)
	case !l.LocalConfirmedAt.IsZero():
		writeCodedError(w, http.StatusConflict, errCodeLinkState, "already confirmed here, waiting for the other server to confirm")
	case !ok && l.PeerKeyHash != "":
		writeCodedError(w, http.StatusConflict, errCodeLinkNotReady, "the phrase was lost when this server restarted, revoke this link and create a new invitation")
	case !ok || p.Phrase == "" || p.PeerKeyHash != l.PeerKeyHash:
		writeCodedError(w, http.StatusConflict, errCodeLinkNotReady, "the other server has not used the invitation yet")
	default:
		return p, true
	}
	return link.Pairing{}, false
}

func toServerLinkPairing(p link.Pairing) serverLinkPairing {
	return serverLinkPairing{Phrase: p.Phrase, PeerName: p.PeerName, PeerFingerprint: p.PeerKeyHash}
}

// handleGetServerLinkPairing handles GET /api/v1/server-links/{id}/pairing.
func (rt *Router) handleGetServerLinkPairing(w http.ResponseWriter, r *http.Request) {
	if !rt.linkingReady(w) {
		return
	}
	if p, ok := rt.currentPairing(w, r, r.PathValue("id")); ok {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, toServerLinkPairing(p))
	}
}

// validLinkAddress accepts host:port that the other server can dial.
func validLinkAddress(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || len(host) > 253 {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsUnspecified() && !ip.IsMulticast()
	}
	return strings.IndexFunc(host, func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '.'
	}) < 0
}

// handleInviteServerLink handles POST /api/v1/server-links/invitations.
func (rt *Router) handleInviteServerLink(w http.ResponseWriter, r *http.Request) {
	var req serverLinkInviteRequest
	actor, ok := rt.linkChange(w, r, &req, func() *stepUpProof { return req.StepUp }, "link another server")
	if !ok || rt.linkLocked(w, r) {
		return
	}
	req.Address = strings.TrimSpace(req.Address)
	if !validLinkAddress(req.Address) {
		writeError(w, http.StatusBadRequest, "address must be host:port, as the other server reaches this one")
		return
	}
	l, code, err := rt.serverLinks.Service.Invite(r.Context(), actor, req.Name, req.Address)
	var ce *coreapi.LinkError
	if errors.As(err, &ce) && ce.Code == coreapi.LinkCodeUnavailable {
		// No other server is involved yet, so the general text would send the admin the wrong way.
		writeCodedError(w, http.StatusConflict, errCodeLinkingUnavailable, "this server cannot listen on that address; use an address that belongs to this server and a free port")
		return
	}
	if err != nil {
		rt.writeLinkError(w, "create link invitation", err)
		return
	}
	res, err := rt.serverLinkResource(r.Context(), l)
	if err != nil {
		rt.internalError(w, "api: read new server link failed", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, serverLinkInvitationResponse{Link: res, Invitation: code})
}

// handleAcceptServerLink handles POST /api/v1/server-links/accept.
func (rt *Router) handleAcceptServerLink(w http.ResponseWriter, r *http.Request) {
	var req serverLinkAcceptRequest
	actor, ok := rt.linkChange(w, r, &req, func() *stepUpProof { return req.StepUp }, "link another server")
	if !ok || rt.linkLocked(w, r) {
		return
	}
	code := strings.TrimSpace(req.Invitation)
	if code == "" {
		writeError(w, http.StatusBadRequest, "invitation is required")
		return
	}
	l, err := rt.serverLinks.Service.Accept(r.Context(), actor, req.Name, code)
	if err != nil {
		// The invitation is a one-time secret and must not reach the log through an error.
		if strings.Contains(err.Error(), code) {
			err = errors.New("the link process returned an error that quotes the invitation")
		}
		rt.writeLinkError(w, "accept link invitation", err)
		return
	}
	res, err := rt.serverLinkResource(r.Context(), l)
	if err != nil {
		rt.internalError(w, "api: read new server link failed", err)
		return
	}
	p, _ := rt.serverLinks.Pairing(l.ID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, serverLinkAcceptResponse{Link: res, Pairing: toServerLinkPairing(p)})
}

func normalizePhrase(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// handleConfirmServerLink handles POST /api/v1/server-links/{id}/confirm. The phrase proves the admin
// compared it, and ties the confirmation to the peer that was shown.
func (rt *Router) handleConfirmServerLink(w http.ResponseWriter, r *http.Request) {
	var req serverLinkConfirmRequest
	actor, ok := rt.linkChange(w, r, &req, func() *stepUpProof { return req.StepUp }, "confirm a server link")
	if !ok || rt.linkLocked(w, r) {
		return
	}
	id := r.PathValue("id")
	p, ok := rt.currentPairing(w, r, id)
	if !ok {
		return
	}
	if subtle.ConstantTimeCompare([]byte(normalizePhrase(req.Phrase)), []byte(normalizePhrase(p.Phrase))) != 1 {
		writeCodedError(w, http.StatusConflict, errCodeLinkPhrase, "the phrases do not match; if the other server really shows a different phrase, revoke this link")
		return
	}
	// A failed confirmation revokes the link, so a dropped connection must not cut it short. The engine call has its own timeout.
	if _, err := rt.serverLinks.Service.Confirm(context.WithoutCancel(r.Context()), actor, id, toStoreGrants(req.Grants)); err != nil {
		rt.writeLinkError(w, "confirm server link", err)
		return
	}
	rt.writeServerLink(w, r, id)
}

// handleSetServerLinkGrants handles PUT /api/v1/server-links/{id}/grants.
func (rt *Router) handleSetServerLinkGrants(w http.ResponseWriter, r *http.Request) {
	var req serverLinkGrantsRequest
	actor, ok := rt.linkChange(w, r, &req, func() *stepUpProof { return req.StepUp }, "change what a linked server may do")
	if !ok {
		return
	}
	if req.Grants == nil {
		writeError(w, http.StatusBadRequest, "grants is required, send an empty list to remove all access")
		return
	}
	id := r.PathValue("id")
	if err := rt.serverLinks.Service.SetGrants(r.Context(), actor, id, toStoreGrants(*req.Grants)); err != nil {
		rt.writeLinkError(w, "set server link grants", err)
		return
	}
	rt.writeServerLink(w, r, id)
}

// handleSuspendServerLink handles POST /api/v1/server-links/{id}/suspend.
func (rt *Router) handleSuspendServerLink(w http.ResponseWriter, r *http.Request) {
	if !rt.linkingReady(w) {
		return
	}
	var req serverLinkSuspendRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	reason := strings.TrimSpace(identity.Sanitize(req.Reason))
	if len(reason) > serverLinkReasonMax {
		writeError(w, http.StatusBadRequest, "reason is too long")
		return
	}
	if reason == "" {
		reason = "suspended here"
	}
	who, id := rt.accessActor(r), r.PathValue("id")
	if err := rt.serverLinks.Service.Suspend(r.Context(), rt.linkActor(r, who.kind, who.id, who.name), id, reason); err != nil {
		rt.writeLinkError(w, "suspend server link", err)
		return
	}
	rt.writeServerLink(w, r, id)
}

// handleResumeServerLink handles POST /api/v1/server-links/{id}/resume.
func (rt *Router) handleResumeServerLink(w http.ResponseWriter, r *http.Request) {
	var req serverLinkStepUpRequest
	actor, ok := rt.linkChange(w, r, &req, func() *stepUpProof { return req.StepUp }, "resume a server link")
	if !ok || rt.linkLocked(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := rt.serverLinks.Service.Resume(r.Context(), actor, id); err != nil {
		rt.writeLinkError(w, "resume server link", err)
		return
	}
	rt.writeServerLink(w, r, id)
}

// handleRevokeServerLink handles DELETE /api/v1/server-links/{id}.
func (rt *Router) handleRevokeServerLink(w http.ResponseWriter, r *http.Request) {
	if !rt.linkingReady(w) {
		return
	}
	who, id := rt.accessActor(r), r.PathValue("id")
	actor := rt.linkActor(r, who.kind, who.id, who.name)
	err := rt.serverLinks.Service.CancelPairing(r.Context(), actor, id)
	// Not pending, or the other side confirmed in between.
	if errors.Is(err, store.ErrLinkState) {
		err = rt.serverLinks.Service.Revoke(r.Context(), actor, id)
	}
	if err != nil {
		rt.writeLinkError(w, "revoke server link", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
