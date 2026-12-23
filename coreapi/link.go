package api

import "context"

// The link role is the one place where secret material crosses this contract: LinkState.State holds
// link keys and LinkInvitation.Invitation is a one-time secret. Never log or display the state.

// Role names passed to the engine process in LEVELRAIL_CORE_ROLE and echoed in Hello.
const (
	RoleDecider = "decider"
	RoleLink    = "link"
	// LinkService is the normalized name a link role process must list in Hello.
	LinkService = "link"
	// LinkMinProtocolMinor is the first minor that carries the link role.
	LinkMinProtocolMinor = 7
)

// Link phases as stored by the server.
const (
	LinkPhasePending = "pending"
	LinkPhaseActive  = "active"
	// LinkPhaseRevoked is a link the server revoked while the peer was away. It serves nothing; the role only
	// tells the peer on the next connection and then reports LinkEventPeerNotified.
	LinkPhaseRevoked = "revoked"
)

// Link error codes. An unknown code is treated as LinkCodeInternal.
const (
	LinkCodeRefused     = "refused"
	LinkCodeInvalid     = "invalid"
	LinkCodeTooLarge    = "too_large"
	LinkCodeConflict    = "conflict"
	LinkCodeExpired     = "expired"
	LinkCodeDuplicate   = "duplicate"
	LinkCodeBusy        = "busy"
	LinkCodeUnavailable = "unavailable"
	LinkCodeInternal    = "internal"
)

// Link event kinds. The server ignores kinds it does not know.
const (
	LinkEventPairingReady   = "pairing_ready"
	LinkEventActive         = "active"
	LinkEventConnected      = "connected"
	LinkEventDisconnected   = "disconnected"
	LinkEventPairingFailed  = "pairing_failed"
	LinkEventDuplicatePeer  = "duplicate_peer"
	LinkEventPeerClosed     = "peer_closed"
	LinkEventInviteAttempt  = "invite_attempt"
	LinkEventKeyRotated     = "key_rotated"
	LinkEventRequestRefused = "request_refused"
	// LinkEventPeerNotified means the peer learned that this server revoked the link, so its keys can go.
	LinkEventPeerNotified = "peer_notified"
)

// Deploy outcomes a receiver reports.
const (
	LinkDeployAccepted        = "accepted"
	LinkDeployPendingApproval = "pending_approval"
	LinkDeployRefused         = "refused"
)

// LinkError is a typed refusal that may cross the contract. Message must be safe to show to a peer.
type LinkError struct{ Code, Message string }

func (e *LinkError) Error() string {
	if e.Message == "" {
		return "link: " + e.Code
	}
	return "link: " + e.Code + ": " + e.Message
}

// LinkLimits bound what the link role may send or hold.
type LinkLimits struct {
	MaxMessageBytes int64
	MaxStateBytes   int64
	MaxInflight     int64
}

// LinkState is one link's opaque blob; Version is the server's compare-and-swap counter.
type LinkState struct {
	LinkID  string
	State   []byte
	Version int64
	Phase   string
}

// LinkStart is everything a fresh link role process needs.
type LinkStart struct {
	ListenAddresses []string
	Limits          LinkLimits
	Links           []LinkState
}

// LinkInviteRequest asks for an invitation; the server chose the link id and checked the admin.
type LinkInviteRequest struct {
	LinkID, Address, LocalName string
	TTLSecs                    int64
}

// LinkInvitation is shown once to the admin and never stored in clear.
type LinkInvitation struct {
	Invitation    string
	ExpiresAtUnix int64
}

// LinkAcceptRequest starts pairing on the dialing side.
type LinkAcceptRequest struct {
	LinkID, Invitation, LocalName string
	AllowPrivateAddress           bool
}

// LinkPairing is what the admin compares; the peer fields are claims by the other side.
type LinkPairing struct {
	Phrase, PeerName, PeerAddress, PeerKeyHash string
	ExpiresAtUnix                              int64
}

// LinkAppStatus is one app of a project the link was granted.
type LinkAppStatus struct {
	Project, Name, Health, Version string
	LastDeployAtUnix               int64
	LastDeployResult               string
}

// LinkNodeStatus is one server's reachability.
type LinkNodeStatus struct {
	Name   string
	Online bool
}

// LinkStatus is a read-only summary; from a peer it is information, not proof.
type LinkStatus struct {
	ServerVersion  string
	ObservedAtUnix int64
	Apps           []LinkAppStatus
	Nodes          []LinkNodeStatus
	Truncated      bool
}

// LinkDeploy is an intent for an existing app. Exactly one of GitRef and ImageDigest is set.
type LinkDeploy struct {
	LinkID, DeployID, Project, App string
	GitRef, ImageDigest            string
	ExpiresAtUnix                  int64
	UserLabel                      string
}

// LinkDeployResult is the receiver's answer.
type LinkDeployResult struct{ Outcome, AttemptID, Reason string }

// LinkEvent is a notice from the link role; Pairing is set for LinkEventPairingReady.
type LinkEvent struct {
	Kind, Detail string
	Pairing      *LinkPairing
}

// LinkCore is what the server may ask of the link role.
type LinkCore interface {
	CreateInvitation(ctx context.Context, r LinkInviteRequest) (LinkInvitation, error)
	AcceptInvitation(ctx context.Context, r LinkAcceptRequest) (LinkPairing, error)
	// ConfirmPairing returns true once both sides confirmed; otherwise LinkEventActive follows.
	ConfirmPairing(ctx context.Context, linkID, peerKeyHash string) (bool, error)
	CancelPairing(ctx context.Context, linkID string) error
	QueryStatus(ctx context.Context, linkID string) (LinkStatus, error)
	RequestDeploy(ctx context.Context, d LinkDeploy) (LinkDeployResult, error)
	// CloseLink ends the session now. A reason that starts with "revoked" also tells the peer, at once or when it
	// returns, until CloseLink is called with another reason.
	CloseLink(ctx context.Context, linkID, reason string) error
}

// LinkHost is the complete list of what the link role may ask of the server. Implementations must
// check the link state, grants and emergency lock on every call; the caller is only trusted to name the link.
type LinkHost interface {
	// SaveState stores the blob when expected is still the stored version and returns the new one.
	SaveState(ctx context.Context, linkID string, state []byte, expected int64) (int64, error)
	ReadStatus(ctx context.Context, linkID string) (LinkStatus, error)
	RequestDeploy(ctx context.Context, d LinkDeploy) (LinkDeployResult, error)
	ReportEvent(ctx context.Context, linkID string, e LinkEvent) error
}
