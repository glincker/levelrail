package link

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/store"
)

// StatusFunc builds the summary a peer may read. It must not report anything outside projects.
type StatusFunc func(ctx context.Context, projects []string) (api.LinkStatus, error)

// DeployFunc starts one allowed deploy. If it queues the work, it must call recheck again right before deploying.
type DeployFunc func(ctx context.Context, d api.LinkDeploy, dec Decision, recheck func(context.Context) error) (attemptID string, err error)

// reasonApproval refuses deploys that must ask: nothing can hold them for an admin yet.
const reasonApproval = "approval_required"

var errNotServed = &api.LinkError{Code: api.LinkCodeUnavailable, Message: "this server does not answer that request"}

// LinkStart hands a fresh process its listen addresses and link states. The supervisor adds the limits.
func (c *Connector) LinkStart(ctx context.Context) (api.LinkStart, error) {
	// ref: bc0a609ee874
	states, err := c.Service.EngineStates(ctx)
	if err != nil {
		return api.LinkStart{}, err
	}
	links, err := c.Service.DB.ListLinks(ctx)
	if err != nil {
		return api.LinkStart{}, err
	}
	var out api.LinkStart
	for _, l := range links {
		live := l.State == store.LinkPending && c.Service.now().Before(l.PairExpiresAt)
		live = live || l.State == store.LinkActive || slices.ContainsFunc(states, func(s State) bool { return s.LinkID == l.ID })
		if live && l.Role == store.LinkRoleListen && l.Address != "" && !slices.Contains(out.ListenAddresses, l.Address) {
			out.ListenAddresses = append(out.ListenAddresses, l.Address)
		}
	}
	for _, s := range states {
		out.Links = append(out.Links, api.LinkState{LinkID: s.LinkID, State: s.Blob, Version: s.Version, Phase: s.Phase})
	}
	// A fresh process has no session yet.
	c.forgetPeers()
	return out, nil
}

// SaveState stores the process's state for one link, encrypted.
func (c *Connector) SaveState(ctx context.Context, linkID string, state []byte, expected int64) (int64, error) {
	if err := c.Service.SaveState(ctx, linkID, expected, state); err != nil {
		return 0, hostError(err)
	}
	return expected + 1, nil
}

// ReadStatus answers a peer's status request with the granted projects only.
func (c *Connector) ReadStatus(ctx context.Context, linkID string) (api.LinkStatus, error) {
	if c.Status == nil {
		return api.LinkStatus{}, errNotServed
	}
	// The contract carries no id for reads, so each one gets its own.
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return api.LinkStatus{}, err
	}
	dec, err := c.Service.Authorize(ctx, Request{
		LinkID: linkID, RequestID: hex.EncodeToString(id), Kind: store.LinkGrantStatus,
		ExpiresAt: c.Service.now().Add(c.Service.Limits.RequestTTL),
	})
	if err != nil {
		return api.LinkStatus{}, hostError(err)
	}
	st, err := c.Status(ctx, dec.Projects)
	if err != nil {
		return api.LinkStatus{}, err
	}
	// Reading takes time, so access that was removed meanwhile must not leave this server.
	if err := c.Service.recheckStatus(ctx, linkID, dec); err != nil {
		return api.LinkStatus{}, hostError(err)
	}
	return st, nil
}

// RequestDeploy decides on a peer's deploy, checks it again right before execution and starts it.
func (c *Connector) RequestDeploy(ctx context.Context, d api.LinkDeploy) (api.LinkDeployResult, error) {
	if c.Deploy == nil {
		return api.LinkDeployResult{}, errNotServed
	}
	dec, err := c.Service.Authorize(ctx, Request{
		LinkID: d.LinkID, RequestID: d.DeployID, Kind: store.LinkGrantDeployExisting,
		ExpiresAt: time.Unix(d.ExpiresAtUnix, 0).UTC(), App: d.App, Project: d.Project, RemoteUser: d.UserLabel,
	})
	if err != nil {
		return refusedDeploy(err)
	}
	if dec.NeedsApproval {
		return api.LinkDeployResult{Outcome: api.LinkDeployRefused, Reason: reasonApproval}, nil
	}
	recheck := func(ctx context.Context) error { return c.Service.Recheck(ctx, d.LinkID, dec) }
	if err := recheck(ctx); err != nil {
		return refusedDeploy(err)
	}
	attempt, err := c.Deploy(ctx, d, dec, recheck)
	if err != nil {
		return refusedDeploy(err)
	}
	return api.LinkDeployResult{Outcome: api.LinkDeployAccepted, AttemptID: attempt}, nil
}

func refusedDeploy(err error) (api.LinkDeployResult, error) {
	var ref *Refusal
	if errors.As(err, &ref) {
		return api.LinkDeployResult{Outcome: api.LinkDeployRefused, Reason: string(ref.Reason)}, nil
	}
	return api.LinkDeployResult{}, hostError(err)
}

// ReportEvent applies the events that change a stored link or its connection. Every other kind is information only.
func (c *Connector) ReportEvent(ctx context.Context, linkID string, e api.LinkEvent) error {
	switch e.Kind {
	case api.LinkEventPairingReady:
		if e.Pairing == nil {
			return &api.LinkError{Code: api.LinkCodeInvalid}
		}
		// The store keeps the first peer, so a later one never changes what the admin compares.
		if err := c.Service.PeerProved(ctx, linkID, e.Pairing.PeerName, e.Pairing.PeerKeyHash); err != nil {
			return hostError(err)
		}
		c.remember(linkID, *e.Pairing)
	case api.LinkEventConnected, api.LinkEventDisconnected, api.LinkEventRequestRefused:
		return c.notePeer(ctx, linkID, e)
	case api.LinkEventPeerNotified:
		return hostError(c.Service.PeerNotified(ctx, linkID))
	case api.LinkEventActive:
		return hostError(c.Service.PeerConfirmed(ctx, linkID))
	case api.LinkEventPairingFailed:
		return hostError(c.Service.CancelPairing(ctx, systemActor(), linkID))
	case api.LinkEventPeerClosed:
		// The other side sends this only when it revoked the link.
		return hostError(c.Service.PeerRevoked(ctx, linkID))
	case api.LinkEventDuplicatePeer:
		return hostError(c.Service.Suspend(ctx, systemActor(), linkID, "the peer key was seen twice"))
	}
	return nil
}

// hostError maps store and permission errors to codes the peer may see. Anything else stays internal.
func hostError(err error) error {
	var ref *Refusal
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrLinkBlobConflict):
		return &api.LinkError{Code: api.LinkCodeConflict}
	case errors.Is(err, ErrStateTooLarge):
		return &api.LinkError{Code: api.LinkCodeTooLarge}
	case errors.Is(err, store.ErrLinkPairingExpired):
		return &api.LinkError{Code: api.LinkCodeExpired}
	case errors.Is(err, ErrInvalidPeer):
		return &api.LinkError{Code: api.LinkCodeInvalid}
	case errors.As(err, &ref):
		return &api.LinkError{Code: api.LinkCodeRefused, Message: string(ref.Reason)}
	case errors.Is(err, store.ErrLinkNotFound), errors.Is(err, store.ErrLinkState), errors.Is(err, store.ErrLinkPeerKeyUsed), errors.Is(err, store.ErrLinkEmergencyLocked):
		return &api.LinkError{Code: api.LinkCodeRefused}
	}
	return err
}
