package link

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/store"
)

const startPoll = 50 * time.Millisecond

// Backend is what the link process asks of the server, plus the state it is started with.
type Backend interface {
	api.LinkHost
	LinkStart(ctx context.Context) (api.LinkStart, error)
}

// Role is the supervised link process.
type Role interface {
	Core() (api.LinkCore, error)
	// Health reports whether the process runs or will run once a link needs it, and if not, why.
	Health() (usable bool, reason string)
	SetEnabled(on bool)
	SetNeeded(needed bool)
	SetBackend(b Backend)
}

// Connector joins the stored links to the link process: it decides when the process may run, passes admin
// actions to it and answers its requests. Every permission check stays in Service.
type Connector struct {
	Service *Service
	Role    Role
	// Enabled reads the runtime switch. An error counts as off.
	Enabled func(ctx context.Context) (bool, error)
	// LocalName is what the other admin sees for this server.
	LocalName string
	// Status and Deploy serve allowed requests; nil refuses them.
	Status StatusFunc
	Deploy DeployFunc

	// syncMu keeps a stale read from switching off a process that a new pairing just asked for.
	syncMu   sync.Mutex
	mu       sync.Mutex
	pairings map[string]Pairing
	peers    map[string]Connection
	refusals map[string]refusalWindow
}

var (
	_ Engine  = (*Connector)(nil)
	_ Backend = (*Connector)(nil)
)

// Attach makes the connector the engine of its service and the backend of the role. Nothing starts until Sync says so.
func (c *Connector) Attach() {
	// ref: 4ec116e659a3
	c.Service.Engine = c
	c.Role.SetBackend(c)
}

// ServesDeploy reports whether a peer's deploy could be carried out here.
func (c *Connector) ServesDeploy() bool { return c.Deploy != nil }

// Tick applies the switch and drops expired pairings and revoke notices. Any failure leaves linking off.
func (c *Connector) Tick(ctx context.Context) error {
	// Keys of a revoked link must not outlive their limit, also while linking is off.
	expired := c.Service.ExpireNotices(ctx)
	on, err := c.Sync(ctx)
	if err != nil || !on {
		return errors.Join(expired, err)
	}
	return errors.Join(expired, c.Service.ExpirePairings(ctx))
}

// Sync lets the link process run only while linking is enabled and a pending or active link exists, or the
// peer of a revoked one still has to be told.
func (c *Connector) Sync(ctx context.Context) (bool, error) {
	c.syncMu.Lock()
	defer c.syncMu.Unlock()
	on, err := c.Enabled(ctx)
	needed := false
	if err == nil && on {
		needed, err = c.needed(ctx)
	}
	on = on && err == nil && c.Service.Sealer != nil
	c.Role.SetNeeded(on && needed)
	c.Role.SetEnabled(on)
	return on, err
}

func (c *Connector) needed(ctx context.Context) (bool, error) {
	links, err := c.Service.DB.ListLinks(ctx)
	if err != nil || slices.ContainsFunc(links, func(l store.Link) bool {
		return l.State == store.LinkActive || l.State == store.LinkPending
	}) {
		return err == nil, err
	}
	notices, _, err := c.Service.pendingNotices(ctx)
	return len(notices) > 0, err
}

// Availability reports whether links can be made and used now, or why not.
func (c *Connector) Availability(ctx context.Context) Availability {
	on, err := c.Sync(ctx)
	switch {
	case err != nil:
		return Availability{Reason: "the linking setting or stored links could not be read"}
	case !on:
		return Availability{Reason: "linking is turned off"}
	}
	if usable, reason := c.Role.Health(); !usable {
		return Availability{Reason: reason}
	}
	return Availability{Available: true}
}

// start wakes the process for a new pairing, whose row already exists, and waits until it answers.
func (c *Connector) start(ctx context.Context) (api.LinkCore, error) {
	if on, err := c.Sync(ctx); err != nil || !on {
		return nil, fmt.Errorf("%w: linking is turned off", ErrUnavailable)
	}
	ctx, cancel := context.WithTimeout(ctx, c.Service.Limits.StartWait)
	defer cancel()
	for {
		lc, err := c.Role.Core()
		if err == nil {
			return lc, nil
		}
		if usable, reason := c.Role.Health(); !usable {
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, reason)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: the link process did not start in time", ErrUnavailable)
		case <-time.After(startPoll):
		}
	}
}

// CreateInvitation starts the process if needed and asks it for a one-time code.
func (c *Connector) CreateInvitation(ctx context.Context, r InvitationRequest) (string, error) {
	lc, err := c.start(ctx)
	if err != nil {
		return "", err
	}
	ttl := int64(r.ExpiresAt.Sub(c.Service.now()) / time.Second)
	if ttl <= 0 {
		return "", store.ErrLinkPairingExpired
	}
	inv, err := lc.CreateInvitation(ctx, api.LinkInviteRequest{LinkID: r.LinkID, Address: r.Address, LocalName: c.LocalName, TTLSecs: ttl})
	return inv.Invitation, err
}

// AcceptInvitation starts the process if needed and dials the inviting server. Private addresses stay refused.
func (c *Connector) AcceptInvitation(ctx context.Context, linkID, code string) (Pairing, error) {
	lc, err := c.start(ctx)
	if err != nil {
		return Pairing{}, err
	}
	p, err := lc.AcceptInvitation(ctx, api.LinkAcceptRequest{LinkID: linkID, Invitation: code, LocalName: c.LocalName})
	if err != nil {
		return Pairing{}, err
	}
	return c.remember(linkID, p), nil
}

// ConfirmPairing passes the admin's confirmation for exactly the peer key that was shown.
func (c *Connector) ConfirmPairing(ctx context.Context, linkID, peerKeyHash string) (bool, error) {
	if peerKeyHash == "" {
		return false, ErrInvalidPeer
	}
	lc, err := c.Role.Core()
	if err != nil {
		return false, err
	}
	return lc.ConfirmPairing(ctx, linkID, peerKeyHash)
}

// OpenLink restarts the process so that it loads the link: state is only handed over at start.
func (c *Connector) OpenLink(ctx context.Context, _ string) error {
	c.Role.SetBackend(c)
	_, err := c.Sync(ctx)
	return err
}

// CloseLink ends the session. If the process cannot confirm that, it is replaced by one that never saw the link.
func (c *Connector) CloseLink(ctx context.Context, linkID, reason string) error {
	c.mu.Lock()
	delete(c.pairings, linkID)
	delete(c.peers, linkID)
	c.mu.Unlock()
	lc, err := c.Role.Core()
	if err == nil {
		err = lc.CloseLink(ctx, linkID, reason)
	}
	if err != nil {
		c.Role.SetBackend(c)
	}
	// Not synced here: stopping the process now could cut off the notice to the peer. The next tick does it.
	return nil
}

// Pairing returns what the admin must compare for a pairing in progress. It is kept in memory only.
func (c *Connector) Pairing(linkID string) (Pairing, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.pairings[linkID]
	return p, ok
}

func (c *Connector) remember(linkID string, p api.LinkPairing) Pairing {
	out := Pairing{Phrase: claim(p.Phrase), PeerName: claim(p.PeerName), PeerKeyHash: p.PeerKeyHash}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pairings == nil {
		c.pairings = map[string]Pairing{}
	}
	c.pairings[linkID] = out
	return out
}
