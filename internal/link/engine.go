// Package link stores links to other control planes and decides what a linked peer may do here.
// Connections, keys and pairing run in the decision engine; every permission check stays in this package.
package link

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrUnavailable means linking cannot run because no suitable engine is present.
var ErrUnavailable = errors.New("linking is unavailable")

// Availability says whether linking can run, and why not.
type Availability struct {
	Available bool
	Reason    string
}

// InvitationRequest asks the engine to listen for one peer.
type InvitationRequest struct {
	LinkID    string
	Address   string
	ExpiresAt time.Time
}

// Reasons passed to CloseLink. The engine tells the peer only about one that starts with "revoked".
const (
	closeRevoked     = "revoked"
	closePeerRevoked = "ended by the peer"
	closeSuspended   = "suspended"
	closeCancelled   = "pairing cancelled"
	// closeNoticeExpired makes the engine forget a revoked link whose peer never came back.
	closeNoticeExpired = "notice expired"
)

// Pairing is what an admin compares before confirming. The name is a claim by the other side.
type Pairing struct{ Phrase, PeerName, PeerKeyHash string }

// Engine runs the connection side of linking. It says which peer is talking and never decides what the peer may do.
type Engine interface {
	Availability(ctx context.Context) Availability
	// CreateInvitation returns the code to hand to the other admin. It is shown once and never stored.
	CreateInvitation(ctx context.Context, r InvitationRequest) (code string, err error)
	// AcceptInvitation returns what the listening side proved, for the admin to compare.
	AcceptInvitation(ctx context.Context, linkID, code string) (Pairing, error)
	// ConfirmPairing names the peer key the admin saw, so a different peer can never be confirmed.
	// It reports whether the other side has confirmed too.
	ConfirmPairing(ctx context.Context, linkID, peerKeyHash string) (active bool, err error)
	// OpenLink loads a stored link again: one that became active outside pairing, or a suspended one that was
	// revoked and whose peer must be told.
	OpenLink(ctx context.Context, linkID string) error
	// CloseLink drops the session and forgets the link's keys held in memory. The peer is told only when
	// the reason starts with closeRevoked.
	CloseLink(ctx context.Context, linkID, reason string) error
}

// Unavailable is the engine used when the real one is missing, too old or not verified. It opens nothing.
type Unavailable struct{ Reason string }

var _ Engine = Unavailable{}

func (u Unavailable) err() error {
	return fmt.Errorf("%w: %s", ErrUnavailable, u.reason())
}

func (u Unavailable) reason() string {
	if u.Reason == "" {
		return "the decision engine is not installed"
	}
	return u.Reason
}

// Availability reports the reason linking cannot run.
func (u Unavailable) Availability(context.Context) Availability {
	return Availability{Reason: u.reason()}
}

// CreateInvitation always fails.
func (u Unavailable) CreateInvitation(context.Context, InvitationRequest) (string, error) {
	return "", u.err()
}

// AcceptInvitation always fails.
func (u Unavailable) AcceptInvitation(context.Context, string, string) (Pairing, error) {
	return Pairing{}, u.err()
}

// ConfirmPairing always fails.
func (u Unavailable) ConfirmPairing(context.Context, string, string) (bool, error) {
	return false, u.err()
}

// OpenLink always fails.
func (u Unavailable) OpenLink(context.Context, string) error { return u.err() }

// CloseLink has nothing to close.
func (u Unavailable) CloseLink(context.Context, string, string) error { return nil }
