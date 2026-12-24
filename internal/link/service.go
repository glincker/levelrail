package link

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/store"
)

// Errors the service returns besides the store's own.
var (
	ErrNoMasterKey   = errors.New("linking needs the master key, and none is loaded")
	ErrInvalidGrant  = errors.New("invalid link grant")
	ErrInvalidName   = errors.New("link name must be 1 to 64 characters")
	ErrInvalidPeer   = errors.New("peer key hash must be a sha256 in lower case hex")
	ErrStateTooLarge = errors.New("link state is too large")
)

const maxNameRunes = 64

// Audit actions written by this package.
const (
	AuditInvited       = "link.invited"
	AuditAccepted      = "link.invitation_accepted"
	AuditPaired        = "link.peer_proved"
	AuditConfirmed     = "link.confirmed"
	AuditPeerConfirmed = "link.peer_confirmed"
	AuditCancelled     = "link.pairing_cancelled"
	AuditExpired       = "link.pairing_expired"
	AuditGrants        = "link.grants_changed"
	AuditSuspended     = "link.suspended"
	AuditResumed       = "link.resumed"
	AuditRevoked       = "link.revoked"
	AuditPeerNotified  = "link.peer_notified"
	AuditNoticeExpired = "link.revoke_notice_expired"
	AuditRefused       = "link.request_refused"
	AuditConnected     = "link.peer_connected"
	AuditDisconnected  = "link.peer_disconnected"
	AuditDeploy        = "link.deploy_allowed"
	AuditNeedsApproval = "link.deploy_needs_approval"
)

// Sealer encrypts link state under the master key. secrets.Manager satisfies it.
type Sealer interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	SetValueWith(ctx context.Context, serviceName, envKey, plaintext string, save func(ciphertext []byte) error) error
}

// Actor is who asked for a change. Callers check root first, and a fresh step-up for anything that adds access.
type Actor struct {
	Type       string
	ID         string
	Name       string
	RemoteAddr string
	ClientKind string
	// OwnerID is the user behind a token actor, empty when the actor is the user.
	OwnerID string
}

// Service owns stored links. It works without an engine: links can always be listed, narrowed and revoked.
type Service struct {
	DB *store.DB
	// Sealer is nil when no master key is loaded, which makes pairing unavailable.
	Sealer Sealer
	// Engine nil means Unavailable.
	Engine Engine
	Limits Limits
	Logger *slog.Logger
	Now    func() time.Time
}

func (s *Service) engine() Engine {
	if s.Engine == nil {
		return Unavailable{}
	}
	return s.Engine
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) warn(msg, id string, err error) {
	if s.Logger != nil {
		s.Logger.Warn(msg, slog.String("link", id), slog.String("error", err.Error()))
	}
}

// Availability reports whether new links can be made and existing ones can connect.
func (s *Service) Availability(ctx context.Context) Availability {
	if s.Sealer == nil {
		return Availability{Reason: ErrNoMasterKey.Error()}
	}
	return s.engine().Availability(ctx)
}

func (s *Service) requireAvailable(ctx context.Context) error {
	if s.Sealer == nil {
		return ErrNoMasterKey
	}
	if a := s.engine().Availability(ctx); !a.Available {
		return fmt.Errorf("%w: %s", ErrUnavailable, a.Reason)
	}
	return nil
}

func (s *Service) audit(a Actor, action, linkID string, status int, detail map[string]string) (store.AuditEntry, error) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return store.AuditEntry{}, err
	}
	d := map[string]string{"link_id": linkID}
	for k, v := range detail {
		d[k] = v
	}
	if a.OwnerID != "" {
		d["owner_id"] = a.OwnerID
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return store.AuditEntry{}, fmt.Errorf("link: encode audit detail: %w", err)
	}
	return store.AuditEntry{
		ID: id, ActorType: a.Type, ActorID: a.ID, ActorName: a.Name, Ability: "root", Method: "LINK", Path: "/links/" + linkID,
		StatusCode: status, RemoteAddr: a.RemoteAddr, CreatedAt: store.FormatAuditTime(s.now()), ClientKind: a.ClientKind,
		Action: action, Detail: string(raw),
	}, nil
}

// peerActor is the link itself. A link is its own principal and never a user, session or token.
func peerActor(l store.Link) Actor {
	return Actor{Type: "link", ID: l.ID, Name: l.PeerName, ClientKind: "link"}
}

func systemActor() Actor {
	return Actor{Type: "system", ID: "links", Name: "links", ClientKind: "system"}
}

// Invite creates a pending link on the listening side and returns the one-time code to give the other admin.
func (s *Service) Invite(ctx context.Context, a Actor, name, address string) (store.Link, string, error) {
	l, err := s.createPending(ctx, a, name, address, store.LinkRoleListen, AuditInvited)
	if err != nil {
		return store.Link{}, "", err
	}
	code, err := s.engine().CreateInvitation(ctx, InvitationRequest{LinkID: l.ID, Address: address, ExpiresAt: l.PairExpiresAt})
	if err != nil {
		s.abandon(ctx, l.ID)
		return store.Link{}, "", fmt.Errorf("link: create invitation: %w", err)
	}
	return l, code, nil
}

// Accept creates a pending link on the dialling side from a pasted code. The code is never stored or logged.
func (s *Service) Accept(ctx context.Context, a Actor, name, code string) (store.Link, error) {
	l, err := s.createPending(ctx, a, name, "", store.LinkRoleDial, AuditAccepted)
	if err != nil {
		return store.Link{}, err
	}
	p, err := s.engine().AcceptInvitation(ctx, l.ID, code)
	if err == nil {
		err = s.PeerProved(ctx, l.ID, p.PeerName, p.PeerKeyHash)
	}
	if err != nil {
		s.abandon(ctx, l.ID)
		return store.Link{}, fmt.Errorf("link: accept invitation: %w", err)
	}
	return s.DB.GetLink(ctx, l.ID)
}

func (s *Service) createPending(ctx context.Context, a Actor, name, address, role, action string) (store.Link, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return store.Link{}, err
	}
	name = strings.TrimSpace(identity.Sanitize(name))
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes {
		return store.Link{}, ErrInvalidName
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return store.Link{}, fmt.Errorf("link: generate id: %w", err)
	}
	now := s.now()
	l := store.Link{
		ID: "lnk_" + hex.EncodeToString(buf), Name: name, Role: role, Address: address, State: store.LinkPending,
		PairExpiresAt: now.Add(min(s.Limits.InviteTTL, maxInviteTTL)), CreatedBy: a.Name, CreatedAt: now, UpdatedAt: now,
	}
	entry, err := s.audit(a, action, l.ID, 201, map[string]string{"name": name})
	if err != nil {
		return store.Link{}, err
	}
	if err := s.DB.CreateLink(ctx, l, entry); err != nil {
		return store.Link{}, err
	}
	return l, nil
}

// abandon removes a pairing the engine refused, also when the caller is already gone.
func (s *Service) abandon(ctx context.Context, id string) {
	if err := s.dropPending(context.WithoutCancel(ctx), systemActor(), id, AuditCancelled); err != nil {
		s.warn("link: remove failed pairing", id, err)
	}
}

func (s *Service) dropPending(ctx context.Context, a Actor, id, action string) error {
	entry, err := s.audit(a, action, id, 200, nil)
	if err != nil {
		return err
	}
	if err := s.DB.DeletePendingLink(ctx, id, entry); err != nil {
		return err
	}
	s.closeSession(ctx, id, closeCancelled)
	return nil
}

// CancelPairing removes a pending link.
func (s *Service) CancelPairing(ctx context.Context, a Actor, id string) error {
	return s.dropPending(ctx, a, id, AuditCancelled)
}

// ExpirePairings removes pending links whose invitation ran out.
func (s *Service) ExpirePairings(ctx context.Context) error {
	links, err := s.DB.ListLinks(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	var errs []error
	for _, l := range links {
		if l.State != store.LinkPending || now.Before(l.PairExpiresAt) {
			continue
		}
		// A link that was cancelled since the list is already gone.
		if err := s.dropPending(ctx, systemActor(), l.ID, AuditExpired); err != nil && !errors.Is(err, store.ErrLinkNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// PeerProved records the peer that proved the invitation. The first peer stays: a repeat is ignored, another is refused.
func (s *Service) PeerProved(ctx context.Context, id, peerName, peerKeyHash string) error {
	if raw, err := hex.DecodeString(peerKeyHash); err != nil || len(raw) != 32 || strings.ToLower(peerKeyHash) != peerKeyHash {
		return ErrInvalidPeer
	}
	peerName = identity.Sanitize(peerName)
	if r := []rune(peerName); len(r) > maxNameRunes {
		peerName = string(r[:maxNameRunes])
	}
	entry, err := s.audit(peerActor(store.Link{ID: id, PeerName: peerName}), AuditPaired, id, 200, map[string]string{"claimed_name": peerName})
	if err != nil {
		return err
	}
	err = s.DB.SetLinkPeer(ctx, id, peerName, peerKeyHash, s.now(), entry)
	if errors.Is(err, store.ErrLinkState) {
		if l, gerr := s.DB.GetLink(ctx, id); gerr == nil && l.State == store.LinkPending && l.PeerKeyHash == peerKeyHash {
			return nil
		}
	}
	return err
}

// Confirm stores this admin's confirmation with the access the peer gets. No grants means the peer sees nothing.
// If the engine cannot tell the peer, the link is revoked and must be paired again.
func (s *Service) Confirm(ctx context.Context, a Actor, id string, grants []store.LinkGrant) (store.Link, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return store.Link{}, err
	}
	grants, err := normalizeGrants(grants, a.Name)
	if err != nil {
		return store.Link{}, err
	}
	if err := s.checkDeployGrants(grants); err != nil {
		return store.Link{}, err
	}
	entry, err := s.audit(a, AuditConfirmed, id, 200, map[string]string{"grants": grantSummary(grants)})
	if err != nil {
		return store.Link{}, err
	}
	l, err := s.DB.ConfirmLinkLocal(ctx, id, grants, s.now(), entry)
	if err != nil {
		return store.Link{}, err
	}
	active, err := s.engine().ConfirmPairing(ctx, id, l.PeerKeyHash)
	if err == nil && active {
		if err = s.PeerConfirmed(ctx, id); err == nil {
			l, err = s.DB.GetLink(ctx, id)
		}
	}
	if err != nil {
		if rerr := s.revoke(context.WithoutCancel(ctx), systemActor(), id, "pairing failed", closeRevoked); rerr != nil {
			s.warn("link: revoke failed pairing", id, rerr)
		}
		return store.Link{}, fmt.Errorf("link: confirm pairing: %w", err)
	}
	return l, nil
}

// PeerConfirmed records that the other admin confirmed. A repeat on an active link is ignored.
func (s *Service) PeerConfirmed(ctx context.Context, id string) error {
	l, err := s.DB.GetLink(ctx, id)
	if err != nil {
		return err
	}
	entry, err := s.audit(peerActor(l), AuditPeerConfirmed, id, 200, nil)
	if err != nil {
		return err
	}
	_, err = s.DB.ConfirmLinkPeer(ctx, id, s.now(), entry)
	if errors.Is(err, store.ErrLinkState) {
		if cur, gerr := s.DB.GetLink(ctx, id); gerr == nil && cur.State == store.LinkActive {
			return nil
		}
	}
	return err
}

// SetGrants replaces what the peer may do. Without a working engine only a reduction is accepted.
func (s *Service) SetGrants(ctx context.Context, a Actor, id string, grants []store.LinkGrant) error {
	grants, err := normalizeGrants(grants, a.Name)
	if err != nil {
		return err
	}
	if err := s.checkDeployGrants(grants); err != nil {
		return err
	}
	entry, err := s.audit(a, AuditGrants, id, 200, map[string]string{"grants": grantSummary(grants)})
	if err != nil {
		return err
	}
	return s.DB.ReplaceLinkGrants(ctx, id, grants, s.requireAvailable(ctx) == nil, s.now(), entry)
}

// Suspend stops a link until it is resumed.
func (s *Service) Suspend(ctx context.Context, a Actor, id, reason string) error {
	entry, err := s.audit(a, AuditSuspended, id, 200, map[string]string{"reason": reason})
	if err != nil {
		return err
	}
	if err := s.DB.SuspendLink(ctx, id, reason, s.now(), entry); err != nil {
		return err
	}
	s.closeSession(ctx, id, closeSuspended)
	return nil
}

// Resume confirms a suspended link again, for example after a restore.
func (s *Service) Resume(ctx context.Context, a Actor, id string) error {
	if err := s.requireAvailable(ctx); err != nil {
		return err
	}
	entry, err := s.audit(a, AuditResumed, id, 200, nil)
	if err != nil {
		return err
	}
	if err := s.DB.ResumeLink(ctx, id, s.now(), entry); err != nil {
		return err
	}
	if err := s.engine().OpenLink(ctx, id); err != nil {
		s.warn("link: open resumed link", id, err)
	}
	return nil
}

// Revoke ends a link at once. It needs neither the engine nor the peer.
func (s *Service) Revoke(ctx context.Context, a Actor, id string) error {
	return s.revoke(ctx, a, id, "revoked here", closeRevoked)
}

// PeerRevoked records that the other side ended the link. The engine calls it.
func (s *Service) PeerRevoked(ctx context.Context, id string) error {
	l, err := s.DB.GetLink(ctx, id)
	if err != nil {
		return err
	}
	if l.State == store.LinkRevoked {
		return s.PeerNotified(ctx, id)
	}
	return s.revoke(ctx, peerActor(l), id, "revoked by the other side", closePeerRevoked)
}

func (s *Service) revoke(ctx context.Context, a Actor, id, reason, closeReason string) error {
	entry, err := s.audit(a, AuditRevoked, id, 200, map[string]string{"reason": reason})
	if err != nil {
		return err
	}
	// Without any engine nobody could ever tell the peer, so there is no reason to keep the keys.
	_, none := s.engine().(Unavailable)
	was, notify, err := s.DB.RevokeLink(ctx, id, reason, closeReason == closeRevoked && !none, s.now(), entry)
	if err != nil {
		return err
	}
	if notify && was.State == store.LinkSuspended {
		// The process forgot this link when it was suspended and must load it again to tell the peer.
		if err := s.engine().OpenLink(context.WithoutCancel(ctx), id); err != nil {
			s.warn("link: tell the peer about the revoke", id, err)
		}
		return nil
	}
	s.closeSession(ctx, id, closeReason)
	return nil
}

// PeerNotified deletes the keys of a revoked link once its peer knows. A repeat is ignored.
func (s *Service) PeerNotified(ctx context.Context, id string) error {
	return s.finishRevoke(ctx, id, AuditPeerNotified)
}

func (s *Service) finishRevoke(ctx context.Context, id, action string) error {
	entry, err := s.audit(systemActor(), action, id, 200, nil)
	if err != nil {
		return err
	}
	if err := s.DB.FinishRevokeLink(ctx, id, entry); err != nil && !errors.Is(err, store.ErrLinkState) {
		return err
	}
	return nil
}

// pendingNotices returns revoked links whose peer still has to be told, and those that waited too long.
func (s *Service) pendingNotices(ctx context.Context) (waiting, overdue []store.Link, err error) {
	links, err := s.DB.RevokedLinksWithKeys(ctx)
	for _, l := range links {
		if s.now().Before(l.UpdatedAt.Add(s.Limits.RevokeNoticeTTL)) {
			waiting = append(waiting, l)
		} else {
			overdue = append(overdue, l)
		}
	}
	return waiting, overdue, err
}

// NoticePending reports whether the peer of a revoked link still has to be told.
func (s *Service) NoticePending(ctx context.Context, id string) (bool, error) {
	waiting, _, err := s.pendingNotices(ctx)
	return slices.ContainsFunc(waiting, func(l store.Link) bool { return l.ID == id }), err
}

// ExpireNotices deletes the keys of revoked links whose peer never came back.
func (s *Service) ExpireNotices(ctx context.Context) error {
	_, overdue, err := s.pendingNotices(ctx)
	errs := []error{err}
	for _, l := range overdue {
		if err := s.finishRevoke(ctx, l.ID, AuditNoticeExpired); err != nil {
			errs = append(errs, err)
			continue
		}
		s.closeSession(ctx, l.ID, closeNoticeExpired)
	}
	return errors.Join(errs...)
}

// closeSession is best effort: the store already refuses the link, whatever the engine does.
func (s *Service) closeSession(ctx context.Context, id, reason string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.Limits.CloseTimeout)
	defer cancel()
	if err := s.engine().CloseLink(ctx, id, reason); err != nil {
		s.warn("link: close session", id, err)
	}
}

// SaveState encrypts and stores the engine's opaque state. version must be the one last read.
func (s *Service) SaveState(ctx context.Context, id string, version int64, state []byte) error {
	if s.Sealer == nil {
		return ErrNoMasterKey
	}
	if len(state) > s.Limits.StateMaxBytes {
		return ErrStateTooLarge
	}
	// Checked again inside SaveLinkBlob; doing it first avoids making a data key for a link that is gone.
	l, err := s.DB.GetLink(ctx, id)
	if err != nil {
		return err
	}
	if l.State == store.LinkRevoked {
		return store.ErrLinkState
	}
	return s.Sealer.SetValueWith(ctx, store.LinkSecretsKey(id), store.LinkStateKey, base64.StdEncoding.EncodeToString(state),
		func(ciphertext []byte) error { return s.DB.SaveLinkBlob(ctx, id, version, ciphertext, s.now()) })
}

// State is the decrypted engine state of one link.
type State struct {
	LinkID  string
	Version int64
	Blob    []byte
	// Phase is one of the contract's link phases.
	Phase string
}

// EngineStates returns the state of every active link, running pairing and revoked link whose peer was not
// told yet, for starting the engine. Suspended links are left out. One unreadable link is logged and skipped so it cannot block the others.
func (s *Service) EngineStates(ctx context.Context) ([]State, error) {
	if s.Sealer == nil {
		return nil, ErrNoMasterKey
	}
	links, err := s.DB.ListLinks(ctx)
	if err != nil {
		return nil, err
	}
	notices, _, err := s.pendingNotices(ctx)
	if err != nil {
		return nil, err
	}
	var out []State
	for _, l := range links {
		var phase string
		switch {
		case l.State == store.LinkActive:
			phase = api.LinkPhaseActive
		case l.State == store.LinkPending && l.BlobVersion > 0 && s.now().Before(l.PairExpiresAt):
			phase = api.LinkPhasePending
		case slices.ContainsFunc(notices, func(n store.Link) bool { return n.ID == l.ID }):
			phase = api.LinkPhaseRevoked
		default:
			continue
		}
		plain, err := s.Sealer.Resolve(ctx, store.LinkSecretsKey(l.ID), store.LinkStateKey)
		if err != nil {
			s.warn("link: read state", l.ID, err)
			continue
		}
		blob, err := base64.StdEncoding.DecodeString(plain)
		if err != nil {
			s.warn("link: decode state", l.ID, errors.New("stored state is not valid"))
			continue
		}
		out = append(out, State{LinkID: l.ID, Version: l.BlobVersion, Blob: blob, Phase: phase})
	}
	return out, nil
}
