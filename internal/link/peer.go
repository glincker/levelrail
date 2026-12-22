package link

import (
	"context"
	"errors"
	"fmt"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/store"
)

// Connection is whether the peer of an active link is connected right now.
type Connection struct {
	Connected bool
	// Since is when the state last changed; zero while nothing is known, for example right after a start.
	Since time.Time
	// Detail is why the last connection ended or was refused.
	Detail string
}

// ErrPeerRefused means the other server answered that it does not share its status.
var ErrPeerRefused = errors.New("the other server refused the request")

// ErrPeerOffline means there is no connection to the other server.
var ErrPeerOffline = errors.New("the other server is not connected")

type refusalWindow struct {
	start time.Time
	count int
}

// notePeer records and audits a connection change of an active link.
func (c *Connector) notePeer(ctx context.Context, linkID string, e api.LinkEvent) error {
	// ref: af625bedb1ba
	now := c.Service.now()
	refused := e.Kind == api.LinkEventRequestRefused
	// Anyone who knows the address can cause a refusal, so it neither counts as contact nor ends a live session.
	if !refused {
		if active, err := c.Service.DB.TouchLink(ctx, linkID, now); err != nil || !active {
			return hostError(err)
		}
	}
	l, err := c.Service.DB.GetLink(ctx, linkID)
	if err != nil || l.State != store.LinkActive {
		return hostError(err)
	}
	action, status, detail := c.applyPeer(linkID, e, now)
	if action == "" {
		return nil
	}
	entry, err := c.Service.audit(peerActor(l), action, linkID, status, detail)
	if err == nil {
		err = c.Service.DB.SaveAuditEntry(ctx, entry)
	}
	return hostError(err)
}

// applyPeer updates the live state and says what to audit; an empty action means nothing.
func (c *Connector) applyPeer(linkID string, e api.LinkEvent, now time.Time) (action string, status int, detail map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, known := c.peers[linkID]
	switch connected := e.Kind == api.LinkEventConnected; {
	case e.Kind == api.LinkEventRequestRefused:
		if c.countRefusal(linkID, now) {
			action, status = AuditRefused, 403
		}
	case !known || cur.Connected != connected:
		cur.Connected, cur.Since = connected, now
		action, status = AuditDisconnected, 200
		if connected {
			action = AuditConnected
		}
	}
	cur.Detail = claim(e.Detail)
	if c.peers == nil {
		c.peers = map[string]Connection{}
	}
	c.peers[linkID] = cur
	if cur.Detail != "" {
		detail = map[string]string{"reason": cur.Detail}
	}
	return action, status, detail
}

// countRefusal reports whether this refusal is still within the audit limit. The caller holds mu.
func (c *Connector) countRefusal(linkID string, now time.Time) bool {
	w := c.refusals[linkID]
	if now.Sub(w.start) >= time.Minute {
		w = refusalWindow{start: now}
	}
	w.count++
	if c.refusals == nil {
		c.refusals = map[string]refusalWindow{}
	}
	c.refusals[linkID] = w
	return w.count <= c.Service.Limits.RefusalAudits
}

func (c *Connector) forgetPeers() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.peers = nil
}

// Connection returns the live state of one link. Without a running link process nothing is connected.
func (c *Connector) Connection(linkID string) Connection {
	_, err := c.Role.Core()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		return Connection{}
	}
	return c.peers[linkID]
}

// PeerStatus asks the other server for what it granted this one. The answer is information, not proof.
func (c *Connector) PeerStatus(ctx context.Context, linkID string) (api.LinkStatus, error) {
	l, err := c.Service.DB.GetLink(ctx, linkID)
	if err != nil {
		return api.LinkStatus{}, err
	}
	if l.State != store.LinkActive {
		return api.LinkStatus{}, store.ErrLinkState
	}
	if a := c.Availability(ctx); !a.Available {
		return api.LinkStatus{}, fmt.Errorf("%w: %s", ErrUnavailable, a.Reason)
	}
	lc, err := c.Role.Core()
	if err != nil {
		return api.LinkStatus{}, fmt.Errorf("%w: the link process is starting", ErrUnavailable)
	}
	st, err := lc.QueryStatus(ctx, linkID)
	if err != nil {
		var le *api.LinkError
		if errors.As(err, &le) {
			switch le.Code {
			case api.LinkCodeRefused:
				return api.LinkStatus{}, ErrPeerRefused
			case api.LinkCodeUnavailable, api.LinkCodeBusy:
				return api.LinkStatus{}, ErrPeerOffline
			}
		}
		return api.LinkStatus{}, fmt.Errorf("link: query status: %w", err)
	}
	return c.cleanStatus(st), nil
}

// cleanStatus makes the peer's text and times safe to show, whatever the peer sent.
func (c *Connector) cleanStatus(in api.LinkStatus) api.LinkStatus {
	latest := c.Service.now().Add(c.Service.Limits.RequestTTL).Unix()
	at := func(sec int64) int64 {
		if sec < 0 || sec > latest {
			return 0
		}
		return sec
	}
	out := api.LinkStatus{ServerVersion: claim(in.ServerVersion), ObservedAtUnix: at(in.ObservedAtUnix), Truncated: in.Truncated}
	for _, a := range in.Apps {
		out.Apps = append(out.Apps, api.LinkAppStatus{
			Project: claim(a.Project), Name: claim(a.Name), Health: claim(a.Health), Version: claim(a.Version),
			LastDeployAtUnix: at(a.LastDeployAtUnix), LastDeployResult: claim(a.LastDeployResult),
		})
	}
	for _, n := range in.Nodes {
		out.Nodes = append(out.Nodes, api.LinkNodeStatus{Name: claim(n.Name), Online: n.Online})
	}
	return out
}
