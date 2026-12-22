package core

import (
	"context"
	"time"

	"google.golang.org/grpc"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/coreapi/wire"
)

// maxStartBytes is larger than the normal message limit because Start carries every link's state.
const maxStartBytes = 16 << 20

// linkClient calls the link role. Every failure is a typed link error, so callers fail closed.
type linkClient struct {
	cc      corev1.LinkServiceClient
	timeout time.Duration
}

var _ api.LinkCore = (*linkClient)(nil)

func newLinkClient(cc grpc.ClientConnInterface, timeout time.Duration) *linkClient {
	// ref: fed3b1fecea3
	return &linkClient{cc: corev1.NewLinkServiceClient(cc), timeout: timeout}
}

func linkCall[Q, R any](ctx context.Context, c *linkClient, fn func(context.Context, *Q, ...grpc.CallOption) (*R, error), q *Q) (*R, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	r, err := fn(ctx, q)
	return r, wire.LinkErrorFromStatus(err)
}

func (c *linkClient) start(ctx context.Context, s api.LinkStart) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, err := c.cc.Start(ctx, wire.ToLinkStart(s), grpc.MaxCallSendMsgSize(maxStartBytes))
	return wire.LinkErrorFromStatus(err)
}

// CreateInvitation asks for a one-time invitation.
func (c *linkClient) CreateInvitation(ctx context.Context, r api.LinkInviteRequest) (api.LinkInvitation, error) {
	v, err := linkCall(ctx, c, c.cc.CreateInvitation, &corev1.LinkCreateInvitationRequest{LinkId: r.LinkID, Address: r.Address, LocalName: r.LocalName, TtlSecs: r.TTLSecs})
	return api.LinkInvitation{Invitation: v.GetInvitation(), ExpiresAtUnix: v.GetExpiresAtUnix()}, err
}

// AcceptInvitation dials the inviting server and returns the phrase to compare.
func (c *linkClient) AcceptInvitation(ctx context.Context, r api.LinkAcceptRequest) (api.LinkPairing, error) {
	v, err := linkCall(ctx, c, c.cc.AcceptInvitation, &corev1.LinkAcceptInvitationRequest{LinkId: r.LinkID, Invitation: r.Invitation, LocalName: r.LocalName, AllowPrivateAddress: r.AllowPrivateAddress})
	return wire.FromLinkPairing(v), err
}

// ConfirmPairing records the local admin's confirmation.
func (c *linkClient) ConfirmPairing(ctx context.Context, linkID, peerKeyHash string) (bool, error) {
	v, err := linkCall(ctx, c, c.cc.ConfirmPairing, &corev1.LinkConfirmPairingRequest{LinkId: linkID, PeerKeyHash: peerKeyHash})
	return err == nil && v.GetActive(), err
}

// CancelPairing drops a pending pairing.
func (c *linkClient) CancelPairing(ctx context.Context, linkID string) error {
	_, err := linkCall(ctx, c, c.cc.CancelPairing, &corev1.LinkCancelPairingRequest{LinkId: linkID})
	return err
}

// QueryStatus asks the other server for its status.
func (c *linkClient) QueryStatus(ctx context.Context, linkID string) (api.LinkStatus, error) {
	v, err := linkCall(ctx, c, c.cc.QueryStatus, &corev1.LinkQueryStatusRequest{LinkId: linkID})
	return wire.FromLinkStatus(v), err
}

// RequestDeploy asks the other server to deploy one of its existing apps.
func (c *linkClient) RequestDeploy(ctx context.Context, d api.LinkDeploy) (api.LinkDeployResult, error) {
	if err := checkLinkDeploy(d, time.Now()); err != nil {
		return api.LinkDeployResult{}, err
	}
	v, err := linkCall(ctx, c, c.cc.RequestDeploy, wire.ToLinkDeploy(d))
	return wire.FromLinkDeployResult(v), err
}

// CloseLink ends the session of a link now.
func (c *linkClient) CloseLink(ctx context.Context, linkID, reason string) error {
	_, err := linkCall(ctx, c, c.cc.CloseLink, &corev1.LinkCloseRequest{LinkId: linkID, Reason: reason})
	return err
}

// checkLinkDeploy refuses an intent that is incomplete, ambiguous or already expired.
func checkLinkDeploy(d api.LinkDeploy, now time.Time) error {
	if d.LinkID == "" || d.DeployID == "" || d.App == "" || (d.GitRef == "") == (d.ImageDigest == "") {
		return &api.LinkError{Code: api.LinkCodeInvalid}
	}
	if d.ExpiresAtUnix <= now.Unix() {
		return &api.LinkError{Code: api.LinkCodeExpired}
	}
	return nil
}
