package fakecore

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"google.golang.org/grpc"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/coreapi/wire"
)

// Link is an in-memory link role for tests. It opens no connection: the peer is imaginary and
// confirms as soon as the local admin does. Wrap it in LinkServer to serve LinkService.
type Link struct {
	// Now is replaceable so expiry can be tested.
	Now func() time.Time

	mu      sync.Mutex
	links   map[string]*fakeLink
	started api.LinkStart
	stream  *linkStream
}

type fakeLink struct {
	active  bool
	expires int64
}

type linkStream struct {
	srv  grpc.BidiStreamingServer[corev1.LinkHostReply, corev1.LinkHostRequest]
	next uint64
	wait map[uint64]chan *corev1.LinkHostReply
	done chan struct{}
}

var _ api.LinkCore = (*Link)(nil)

// NewLink returns an empty fake link role.
func NewLink() *Link { return &Link{Now: time.Now, links: map[string]*fakeLink{}} }

// Started returns the last Start request.
func (l *Link) Started() api.LinkStart {
	// ref: 41d9a11345e5
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.started
}

func fakePairing(expires int64) api.LinkPairing {
	return api.LinkPairing{Phrase: "alpha bravo", PeerName: "fake-peer", PeerAddress: "fake.invalid:0", PeerKeyHash: "fake-key-hash", ExpiresAtUnix: expires}
}

// CreateInvitation records a pending link.
func (l *Link) CreateInvitation(_ context.Context, r api.LinkInviteRequest) (api.LinkInvitation, error) {
	exp, err := l.add(r.LinkID, time.Duration(r.TTLSecs)*time.Second)
	return api.LinkInvitation{Invitation: "fake-invitation-" + r.LinkID, ExpiresAtUnix: exp}, err
}

// AcceptInvitation records a pending link and returns a fixed phrase.
func (l *Link) AcceptInvitation(_ context.Context, r api.LinkAcceptRequest) (api.LinkPairing, error) {
	if r.Invitation == "" {
		return api.LinkPairing{}, &api.LinkError{Code: api.LinkCodeInvalid}
	}
	exp, err := l.add(r.LinkID, 10*time.Minute)
	if err != nil {
		return api.LinkPairing{}, err
	}
	return fakePairing(exp), nil
}

func (l *Link) add(id string, ttl time.Duration) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if id == "" || ttl <= 0 {
		return 0, &api.LinkError{Code: api.LinkCodeInvalid}
	}
	if l.links[id] != nil {
		return 0, &api.LinkError{Code: api.LinkCodeDuplicate}
	}
	exp := l.Now().Add(ttl).Unix()
	l.links[id] = &fakeLink{expires: exp}
	return exp, nil
}

// ConfirmPairing activates a pending link when the key hash is the one that was shown.
func (l *Link) ConfirmPairing(_ context.Context, id, keyHash string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := l.links[id]
	switch {
	case k == nil || keyHash != fakePairing(0).PeerKeyHash:
		return false, &api.LinkError{Code: api.LinkCodeRefused}
	case !k.active && l.Now().Unix() >= k.expires:
		delete(l.links, id)
		return false, &api.LinkError{Code: api.LinkCodeExpired}
	}
	k.active = true
	return true, nil
}

// CancelPairing drops a pending link.
func (l *Link) CancelPairing(ctx context.Context, id string) error { return l.CloseLink(ctx, id, "") }

// CloseLink drops a link; an unknown one is not an error so revoking stays idempotent.
func (l *Link) CloseLink(_ context.Context, id, _ string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.links, id)
	return nil
}

func (l *Link) isActive(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if k := l.links[id]; k == nil || !k.active {
		return &api.LinkError{Code: api.LinkCodeRefused}
	}
	return nil
}

// QueryStatus answers with one fixed app.
func (l *Link) QueryStatus(_ context.Context, id string) (api.LinkStatus, error) {
	if err := l.isActive(id); err != nil {
		return api.LinkStatus{}, err
	}
	return api.LinkStatus{ServerVersion: "fake", ObservedAtUnix: l.Now().Unix(), Apps: []api.LinkAppStatus{{Project: "demo", Name: "web", Health: "healthy", Version: "1"}},
		Nodes: []api.LinkNodeStatus{{Name: "fake-node", Online: true}}}, nil
}

// RequestDeploy accepts a deploy on an active link.
func (l *Link) RequestDeploy(_ context.Context, d api.LinkDeploy) (api.LinkDeployResult, error) {
	if err := l.isActive(d.LinkID); err != nil {
		return api.LinkDeployResult{}, err
	}
	return api.LinkDeployResult{Outcome: api.LinkDeployAccepted, AttemptID: "fake-" + d.DeployID}, nil
}

// LinkServer exposes a Link over gRPC, the way a real link role process does.
type LinkServer struct {
	corev1.UnimplementedLinkServiceServer
	L *Link
}

// Start refuses to run before Attach is open, as the contract asks.
func (s LinkServer) Start(_ context.Context, r *corev1.LinkStartRequest) (*corev1.LinkStartResponse, error) {
	s.L.mu.Lock()
	defer s.L.mu.Unlock()
	if s.L.stream == nil {
		return nil, wire.LinkStatusError(&api.LinkError{Code: api.LinkCodeUnavailable, Message: "attach first"})
	}
	s.L.started = wire.FromLinkStart(r)
	for _, k := range s.L.started.Links {
		s.L.links[k.LinkID] = &fakeLink{active: k.Phase == api.LinkPhaseActive, expires: s.L.Now().Add(time.Minute).Unix()}
	}
	return &corev1.LinkStartResponse{Listening: r.GetListenAddresses()}, nil
}

// CreateInvitation adapts the call.
func (s LinkServer) CreateInvitation(ctx context.Context, r *corev1.LinkCreateInvitationRequest) (*corev1.LinkInvitation, error) {
	v, err := s.L.CreateInvitation(ctx, api.LinkInviteRequest{LinkID: r.GetLinkId(), Address: r.GetAddress(), LocalName: r.GetLocalName(), TTLSecs: r.GetTtlSecs()})
	return &corev1.LinkInvitation{Invitation: v.Invitation, ExpiresAtUnix: v.ExpiresAtUnix}, wire.LinkStatusError(err)
}

// AcceptInvitation adapts the call.
func (s LinkServer) AcceptInvitation(ctx context.Context, r *corev1.LinkAcceptInvitationRequest) (*corev1.LinkPairing, error) {
	v, err := s.L.AcceptInvitation(ctx, api.LinkAcceptRequest{LinkID: r.GetLinkId(), Invitation: r.GetInvitation(), LocalName: r.GetLocalName(), AllowPrivateAddress: r.GetAllowPrivateAddress()})
	return wire.ToLinkPairing(v), wire.LinkStatusError(err)
}

// ConfirmPairing adapts the call.
func (s LinkServer) ConfirmPairing(ctx context.Context, r *corev1.LinkConfirmPairingRequest) (*corev1.LinkConfirmPairingResponse, error) {
	v, err := s.L.ConfirmPairing(ctx, r.GetLinkId(), r.GetPeerKeyHash())
	return &corev1.LinkConfirmPairingResponse{Active: v}, wire.LinkStatusError(err)
}

// CancelPairing adapts the call.
func (s LinkServer) CancelPairing(ctx context.Context, r *corev1.LinkCancelPairingRequest) (*corev1.LinkCancelPairingResponse, error) {
	return &corev1.LinkCancelPairingResponse{}, wire.LinkStatusError(s.L.CancelPairing(ctx, r.GetLinkId()))
}

// QueryStatus adapts the call.
func (s LinkServer) QueryStatus(ctx context.Context, r *corev1.LinkQueryStatusRequest) (*corev1.LinkStatus, error) {
	v, err := s.L.QueryStatus(ctx, r.GetLinkId())
	return wire.ToLinkStatus(v), wire.LinkStatusError(err)
}

// RequestDeploy adapts the call.
func (s LinkServer) RequestDeploy(ctx context.Context, r *corev1.LinkDeployRequest) (*corev1.LinkDeployResult, error) {
	v, err := s.L.RequestDeploy(ctx, wire.FromLinkDeploy(r))
	return wire.ToLinkDeployResult(v), wire.LinkStatusError(err)
}

// CloseLink adapts the call.
func (s LinkServer) CloseLink(ctx context.Context, r *corev1.LinkCloseRequest) (*corev1.LinkCloseResponse, error) {
	return &corev1.LinkCloseResponse{}, wire.LinkStatusError(s.L.CloseLink(ctx, r.GetLinkId(), r.GetReason()))
}

// Attach keeps one stream open and routes replies to Ask.
func (s LinkServer) Attach(srv grpc.BidiStreamingServer[corev1.LinkHostReply, corev1.LinkHostRequest]) error {
	st := &linkStream{srv: srv, wait: map[uint64]chan *corev1.LinkHostReply{}, done: make(chan struct{})}
	s.L.mu.Lock()
	if s.L.stream != nil {
		s.L.mu.Unlock()
		return wire.LinkStatusError(&api.LinkError{Code: api.LinkCodeDuplicate})
	}
	s.L.stream = st
	err := srv.Send(&corev1.LinkHostRequest{Body: &corev1.LinkHostRequest_Ready{Ready: &corev1.LinkReady{}}})
	s.L.mu.Unlock()
	defer func() {
		s.L.mu.Lock()
		s.L.stream = nil
		s.L.mu.Unlock()
		close(st.done)
	}()
	for err == nil {
		var rep *corev1.LinkHostReply
		if rep, err = srv.Recv(); err != nil {
			break
		}
		s.L.mu.Lock()
		ch := st.wait[rep.GetRequestId()]
		delete(st.wait, rep.GetRequestId())
		s.L.mu.Unlock()
		if ch != nil {
			ch <- rep
		}
	}
	return err
}

// Ask sends one raw request to the server and waits for its reply. A zero request id is numbered
// here; a set one is sent as is, so tests can act as a misbehaving link role.
func (l *Link) Ask(ctx context.Context, r *corev1.LinkHostRequest) (*corev1.LinkHostReply, error) {
	l.mu.Lock()
	st := l.stream
	if st == nil {
		l.mu.Unlock()
		return nil, errors.New("no attached server")
	}
	if r.RequestId == 0 {
		st.next++
		r.RequestId = st.next
	}
	st.next = max(st.next, r.RequestId)
	ch := make(chan *corev1.LinkHostReply, 1)
	st.wait[r.RequestId] = ch
	err := st.srv.Send(r)
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case rep := <-ch:
		return rep, nil
	case <-st.done:
		return nil, errors.New("stream closed before reply " + strconv.FormatUint(r.RequestId, 10))
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
