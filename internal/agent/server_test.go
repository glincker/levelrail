package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/store"
)

// fakeEnrollStore is a hand-written fake for EnrollStore, the same
// "not a mocking framework" convention every other package's tests in
// this codebase already follow.
type fakeEnrollStore struct {
	tokens map[string]*store.NodeJoinToken // keyed by hash
	nodes  map[string]*store.Node          // keyed by ID
	names  map[string]bool                 // taken names, for ErrNodeNameTaken

	markUsedErr error
	saveNodeErr error
	getNodeErr  error

	updateStatusMu []store.NodeStatus // records every UpdateNodeStatus call, in order

	// touchMu guards lastTouchedID and touchCount; TouchNodeLastSeen runs from both Session and the heartbeat goroutine.
	touchMu       sync.Mutex
	lastTouchedID string
	touchCount    int

	agentInfoMu sync.Mutex
	agentInfo   map[string]store.NodeAgentInfo
}

func newFakeEnrollStore() *fakeEnrollStore {
	return &fakeEnrollStore{
		tokens: map[string]*store.NodeJoinToken{},
		nodes:  map[string]*store.Node{},
		names:  map[string]bool{},
	}
}

func (f *fakeEnrollStore) GetNodeJoinTokenByHash(_ context.Context, hash string) (*store.NodeJoinToken, error) {
	t, ok := f.tokens[hash]
	if !ok {
		return nil, store.ErrNodeJoinTokenNotFound
	}
	cp := *t
	return &cp, nil
}

func (f *fakeEnrollStore) MarkNodeJoinTokenUsed(_ context.Context, id string) error {
	if f.markUsedErr != nil {
		return f.markUsedErr
	}
	for _, t := range f.tokens {
		if t.ID == id {
			if t.UsedAt != nil {
				return store.ErrNodeJoinTokenAlreadyUsed
			}
			now := time.Now()
			t.UsedAt = &now
			return nil
		}
	}
	return store.ErrNodeJoinTokenNotFound
}

func (f *fakeEnrollStore) SaveNode(_ context.Context, n store.Node) error {
	if f.saveNodeErr != nil {
		return f.saveNodeErr
	}
	if f.names[n.Name] {
		return store.ErrNodeNameTaken
	}
	f.names[n.Name] = true
	cp := n
	f.nodes[n.ID] = &cp
	return nil
}

func (f *fakeEnrollStore) GetNode(_ context.Context, id string) (*store.Node, error) {
	if f.getNodeErr != nil {
		return nil, f.getNodeErr
	}
	n, ok := f.nodes[id]
	if !ok {
		return nil, store.ErrNodeNotFound
	}
	cp := *n
	return &cp, nil
}

func (f *fakeEnrollStore) UpdateNodeStatus(_ context.Context, id string, status store.NodeStatus) error {
	f.updateStatusMu = append(f.updateStatusMu, status)
	if n, ok := f.nodes[id]; ok {
		n.Status = status
	}
	return nil
}

func (f *fakeEnrollStore) TouchNodeLastSeen(_ context.Context, id string) error {
	f.touchMu.Lock()
	defer f.touchMu.Unlock()
	f.lastTouchedID = id
	f.touchCount++
	return nil
}

func (f *fakeEnrollStore) touchStats() (id string, count int) {
	f.touchMu.Lock()
	defer f.touchMu.Unlock()
	return f.lastTouchedID, f.touchCount
}

func seedJoinToken(f *fakeEnrollStore, plaintext string, expiresIn time.Duration) {
	f.tokens[hashJoinToken(plaintext)] = &store.NodeJoinToken{
		ID: "njt_" + plaintext, TokenHash: hashJoinToken(plaintext),
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(expiresIn),
	}
}

func TestServer_Enroll_Success(t *testing.T) {
	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA() error = %v", err)
	}
	st := newFakeEnrollStore()
	seedJoinToken(st, "plaintext-token", time.Hour)
	srv := NewServer(ca, st, NewRegistry(), nil)

	resp, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "plaintext-token", NodeName: "worker-1"})
	if err != nil {
		t.Fatalf("Enroll() error = %v", err)
	}
	if resp.GetNodeId() == "" {
		t.Error("NodeId is empty")
	}
	if len(resp.GetClientCertPem()) == 0 || len(resp.GetCaCertPem()) == 0 {
		t.Errorf("resp = %+v, want the certificate and CA populated", resp)
	}
	verifyChain(t, resp.GetCaCertPem(), resp.GetClientCertPem())

	node, err := st.GetNode(context.Background(), resp.GetNodeId())
	if err != nil {
		t.Fatalf("GetNode() error = %v", err)
	}
	if node.Name != "worker-1" || node.Status != store.NodeStatusPending {
		t.Errorf("saved node = %+v, want Name=worker-1 Status=pending", node)
	}
	if node.CertFingerprint == "" {
		t.Error("saved node has no CertFingerprint")
	}

	// The token must be consumed, not reusable.
	tok := st.tokens[hashJoinToken("plaintext-token")]
	if tok.UsedAt == nil {
		t.Error("join token UsedAt not set after a successful Enroll")
	}
}

func TestServer_Enroll_InvalidToken(t *testing.T) {
	ca, _ := GenerateCA()
	srv := NewServer(ca, newFakeEnrollStore(), NewRegistry(), nil)

	_, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "nonexistent", NodeName: "worker-1"})
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("Enroll() error = %v, want codes.Unauthenticated", err)
	}
}

func TestServer_Enroll_ExpiredToken(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	seedJoinToken(st, "plaintext-token", -time.Hour) // already expired
	srv := NewServer(ca, st, NewRegistry(), nil)

	_, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "plaintext-token", NodeName: "worker-1"})
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("Enroll() error = %v, want codes.Unauthenticated", err)
	}
}

func TestServer_Enroll_AlreadyUsedToken(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	seedJoinToken(st, "plaintext-token", time.Hour)
	srv := NewServer(ca, st, NewRegistry(), nil)

	if _, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "plaintext-token", NodeName: "worker-1"}); err != nil {
		t.Fatalf("first Enroll() error = %v", err)
	}
	_, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "plaintext-token", NodeName: "worker-2"})
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("second Enroll() (reused token) error = %v, want codes.Unauthenticated", err)
	}
}

func TestServer_Enroll_DuplicateNodeName(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	seedJoinToken(st, "token-1", time.Hour)
	seedJoinToken(st, "token-2", time.Hour)
	srv := NewServer(ca, st, NewRegistry(), nil)

	if _, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "token-1", NodeName: "worker-1"}); err != nil {
		t.Fatalf("first Enroll() error = %v", err)
	}
	_, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "token-2", NodeName: "worker-1"})
	if status.Code(err) != codes.AlreadyExists {
		t.Errorf("Enroll() with a taken name error = %v, want codes.AlreadyExists", err)
	}
}

func TestServer_Enroll_MissingFields(t *testing.T) {
	ca, _ := GenerateCA()
	srv := NewServer(ca, newFakeEnrollStore(), NewRegistry(), nil)

	if _, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{NodeName: "worker-1"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("missing join_token: error = %v, want codes.InvalidArgument", err)
	}
	if _, err := srv.Enroll(context.Background(), &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "x"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("missing node_name: error = %v, want codes.InvalidArgument", err)
	}
}

// Hand-written fake of the Session stream, so Session runs without a network connection.
type fakeAgentSessionServer struct {
	ctx     context.Context
	recv    chan *agentpb.AgentMessage
	sent    chan *agentpb.ControlMessage
	recvErr error
}

func (f *fakeAgentSessionServer) Send(msg *agentpb.ControlMessage) error {
	f.sent <- msg
	return nil
}
func (f *fakeAgentSessionServer) Recv() (*agentpb.AgentMessage, error) {
	msg, ok := <-f.recv
	if !ok {
		return nil, f.recvErr
	}
	return msg, nil
}
func (f *fakeAgentSessionServer) Context() context.Context     { return f.ctx }
func (f *fakeAgentSessionServer) SetHeader(metadata.MD) error  { return nil }
func (f *fakeAgentSessionServer) SendHeader(metadata.MD) error { return nil }
func (f *fakeAgentSessionServer) SetTrailer(metadata.MD)       {}
func (f *fakeAgentSessionServer) SendMsg(any) error            { return nil }
func (f *fakeAgentSessionServer) RecvMsg(any) error            { return nil }

// Attaches real peer info so peerIdentity extraction runs for real instead of being mocked.
func ctxWithPeerCert(certPEM []byte) context.Context {
	block, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		panic(err)
	}
	return peer.NewContext(context.Background(), &peer.Peer{
		AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}},
	})
}

func TestServer_Session_Success(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	certPEM, _, err := issueClientCert(ca, "node-1")
	if err != nil {
		t.Fatalf("issueClientCert() error = %v", err)
	}
	fp, err := certFingerprintFromPEM(certPEM)
	if err != nil {
		t.Fatalf("certFingerprintFromPEM() error = %v", err)
	}
	now := time.Now()
	st.nodes["node-1"] = &store.Node{ID: "node-1", Name: "worker-1", CertFingerprint: fp, CreatedAt: now, UpdatedAt: now}

	registry := NewRegistry()
	srv := NewServer(ca, st, registry, nil)

	stream := &fakeAgentSessionServer{
		ctx:  ctxWithPeerCert(certPEM),
		recv: make(chan *agentpb.AgentMessage),
		sent: make(chan *agentpb.ControlMessage, 4),
	}

	sessionDone := make(chan error, 1)
	go func() { sessionDone <- srv.Session(stream) }()

	// Give Session a moment to register the transport before checking.
	deadline := time.After(2 * time.Second)
	for {
		if _, err := registry.Get("node-1"); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for the transport to be registered")
		case <-time.After(10 * time.Millisecond):
		}
	}

	if lastID, _ := st.touchStats(); lastID != "node-1" {
		t.Errorf("lastTouchedID = %q, want node-1", lastID)
	}
	if len(st.updateStatusMu) == 0 || st.updateStatusMu[0] != store.NodeStatusOnline {
		t.Errorf("updateStatusMu = %v, want first entry Online", st.updateStatusMu)
	}

	// Ending the stream must unregister the transport and mark the node
	// offline.
	stream.recvErr = errors.New("connection reset")
	close(stream.recv)

	select {
	case err := <-sessionDone:
		if err != nil {
			t.Errorf("Session() error = %v, want nil (a stream ending is not itself a Session failure)", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Session() to return")
	}

	if _, err := registry.Get("node-1"); err == nil {
		t.Error("transport still registered after the session ended")
	}
	if st.updateStatusMu[len(st.updateStatusMu)-1] != store.NodeStatusOffline {
		t.Errorf("final status = %v, want Offline", st.updateStatusMu[len(st.updateStatusMu)-1])
	}
}

// changeOnTouchStore runs change after Session's first certificate check and before the session is tracked.
type changeOnTouchStore struct {
	*fakeEnrollStore
	change func()
}

func (c *changeOnTouchStore) TouchNodeLastSeen(ctx context.Context, id string) error {
	c.change()
	return c.fakeEnrollStore.TouchNodeLastSeen(ctx, id)
}

func TestServer_Session_RefusesNodeChangedWhileConnecting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*fakeEnrollStore, *Server)
		want   codes.Code
	}{
		{"revoked", func(st *fakeEnrollStore, srv *Server) {
			now := time.Now()
			st.nodes["node-1"].CertRevokedAt = &now
			srv.Disconnect("node-1")
		}, codes.PermissionDenied},
		{"certificate replaced", func(st *fakeEnrollStore, _ *Server) { st.nodes["node-1"].CertFingerprint = "other" }, codes.Unauthenticated},
		{"removed", func(st *fakeEnrollStore, _ *Server) { delete(st.nodes, "node-1") }, codes.Unauthenticated},
		{"unreadable", func(st *fakeEnrollStore, _ *Server) { st.getNodeErr = errors.New("db down") }, codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ca, _ := GenerateCA()
			certPEM, _, err := issueClientCert(ca, "node-1")
			if err != nil {
				t.Fatal(err)
			}
			fp, err := certFingerprintFromPEM(certPEM)
			if err != nil {
				t.Fatal(err)
			}
			fake := newFakeEnrollStore()
			fake.nodes["node-1"] = &store.Node{ID: "node-1", Name: "worker-1", CertFingerprint: fp}
			st := &changeOnTouchStore{fakeEnrollStore: fake}
			registry := NewRegistry()
			srv := NewServer(ca, st, registry, nil)
			st.change = func() { tc.change(fake, srv) }

			stream := &fakeAgentSessionServer{ctx: ctxWithPeerCert(certPEM), recv: make(chan *agentpb.AgentMessage), sent: make(chan *agentpb.ControlMessage, 4)}
			done := make(chan error, 1)
			go func() { done <- srv.Session(stream) }()
			select {
			case err := <-done:
				if status.Code(err) != tc.want {
					t.Fatalf("Session() error = %v, want %v", err, tc.want)
				}
			case <-time.After(2 * time.Second):
				close(stream.recv)
				t.Fatal("session stayed open")
			}
			if _, err := registry.Get("node-1"); err == nil {
				t.Error("transport is registered")
			}
			if got := fake.updateStatusMu; got[len(got)-1] != store.NodeStatusOffline {
				t.Errorf("statuses = %v, want offline last", got)
			}
		})
	}
}

// changeOnRecheckStore runs change during Session's second node read, when the session is already tracked.
type changeOnRecheckStore struct {
	*fakeEnrollStore
	reads  int
	change func()
}

func (c *changeOnRecheckStore) GetNode(ctx context.Context, id string) (*store.Node, error) {
	if c.reads++; c.reads == 2 {
		c.change()
	}
	return c.fakeEnrollStore.GetNode(ctx, id)
}

func TestServer_Session_ReplacedWhileConnectingKeepsNewerTransport(t *testing.T) {
	ca, _ := GenerateCA()
	certPEM, _, err := issueClientCert(ca, "node-1")
	if err != nil {
		t.Fatal(err)
	}
	fp, err := certFingerprintFromPEM(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeEnrollStore()
	fake.nodes["node-1"] = &store.Node{ID: "node-1", Name: "worker-1", CertFingerprint: fp}
	st := &changeOnRecheckStore{fakeEnrollStore: fake}
	registry := NewRegistry()
	srv := NewServer(ca, st, registry, nil)
	newerTransport := &fakeMeshTransport{}
	var newer *liveSession
	st.change = func() {
		newer = srv.trackSession("node-1", nil)
		if !srv.registerSession("node-1", newer, newerTransport) {
			t.Error("the current session was not registered")
		}
	}

	stream := &fakeAgentSessionServer{ctx: ctxWithPeerCert(certPEM), recv: make(chan *agentpb.AgentMessage), sent: make(chan *agentpb.ControlMessage, 4)}
	done := make(chan error, 1)
	go func() { done <- srv.Session(stream) }()
	select {
	case err := <-done:
		if status.Code(err) != codes.Aborted {
			t.Fatalf("Session() error = %v, want Aborted", err)
		}
	case <-time.After(2 * time.Second):
		close(stream.recv)
		t.Fatal("replaced session stayed open")
	}
	if got, err := registry.Get("node-1"); err != nil || got != Transport(newerTransport) {
		t.Fatalf("registered transport = %v, %v, want the newer session's", got, err)
	}
	if !srv.untrackSession("node-1", newer) {
		t.Fatal("the newer session is no longer current")
	}
	if _, err := registry.Get("node-1"); err == nil {
		t.Error("transport still registered after its session was untracked")
	}
}

// TestServer_NotifyShutdown_SendsGoAway checks NotifyShutdown reaches every live session, so agents close early.
func TestServer_NotifyShutdown_SendsGoAway(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	certPEM, _, err := issueClientCert(ca, "node-1")
	if err != nil {
		t.Fatalf("issueClientCert() error = %v", err)
	}
	fp, err := certFingerprintFromPEM(certPEM)
	if err != nil {
		t.Fatalf("certFingerprintFromPEM() error = %v", err)
	}
	now := time.Now()
	st.nodes["node-1"] = &store.Node{ID: "node-1", Name: "worker-1", CertFingerprint: fp, CreatedAt: now, UpdatedAt: now}

	registry := NewRegistry()
	srv := NewServer(ca, st, registry, nil)

	stream := &fakeAgentSessionServer{
		ctx:  ctxWithPeerCert(certPEM),
		recv: make(chan *agentpb.AgentMessage),
		sent: make(chan *agentpb.ControlMessage, 4),
	}

	sessionDone := make(chan error, 1)
	go func() { sessionDone <- srv.Session(stream) }()

	deadline := time.After(2 * time.Second)
	for {
		if _, err := registry.Get("node-1"); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for the transport to be registered")
		case <-time.After(10 * time.Millisecond):
		}
	}

	srv.NotifyShutdown()

	// Config pushes can precede the GoAway frame, so skip until it arrives.
	timeout := time.After(2 * time.Second)
	for gotGoAway := false; !gotGoAway; {
		select {
		case msg := <-stream.sent:
			gotGoAway = msg.GetGoAway() != nil
		case <-timeout:
			t.Fatal("timed out waiting for the GoAway frame")
		}
	}

	stream.recvErr = errors.New("connection reset")
	close(stream.recv)
	select {
	case err := <-sessionDone:
		if err != nil {
			t.Logf("session ended: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Session() to return")
	}
}

// heartbeatFrame builds the AgentMessage a real agent sends to signal
// liveness, the same frame client.go's own heartbeatLoop emits.
func heartbeatFrame() *agentpb.AgentMessage {
	return &agentpb.AgentMessage{Payload: &agentpb.AgentMessage_Heartbeat{Heartbeat: &agentpb.Heartbeat{}}}
}

// TestServer_Session_HeartbeatFrame_TouchesLastSeen checks last_seen_at advances only on real Heartbeat frames.
func TestServer_Session_HeartbeatFrame_TouchesLastSeen(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	certPEM, _, err := issueClientCert(ca, "node-1")
	if err != nil {
		t.Fatalf("issueClientCert() error = %v", err)
	}
	fp, err := certFingerprintFromPEM(certPEM)
	if err != nil {
		t.Fatalf("certFingerprintFromPEM() error = %v", err)
	}
	now := time.Now()
	st.nodes["node-1"] = &store.Node{ID: "node-1", Name: "worker-1", CertFingerprint: fp, CreatedAt: now, UpdatedAt: now}

	registry := NewRegistry()
	srv := NewServer(ca, st, registry, nil)

	stream := &fakeAgentSessionServer{
		ctx:  ctxWithPeerCert(certPEM),
		recv: make(chan *agentpb.AgentMessage),
		sent: make(chan *agentpb.ControlMessage, 4),
	}

	sessionDone := make(chan error, 1)
	go func() { sessionDone <- srv.Session(stream) }()

	// The connect-time touch (Session's own synchronous call) happens
	// before any frame is ever read, so wait for exactly that first.
	waitForTouchCount(t, st, 1)

	// Frames are sent one at a time because heartbeat delivery coalesces back-to-back signals.
	for i := 1; i <= 3; i++ {
		stream.recv <- heartbeatFrame()
		waitForTouchCount(t, st, 1+i)
	}

	stream.recvErr = errors.New("connection reset")
	close(stream.recv)

	select {
	case err := <-sessionDone:
		if err != nil {
			t.Logf("session ended: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Session() to return")
	}

	// The heartbeat loop must actually stop once the session ends.
	_, countAtEnd := st.touchStats()
	time.Sleep(50 * time.Millisecond)
	_, countAfterWait := st.touchStats()
	if countAfterWait != countAtEnd {
		t.Errorf("touch count kept growing after Session() returned (%d -> %d), want the heartbeat loop to have stopped", countAtEnd, countAfterWait)
	}
}

// TestServer_Session_NoHeartbeatFrames_LastSeenDoesNotAdvance checks a silent open stream does not advance last_seen_at.
func TestServer_Session_NoHeartbeatFrames_LastSeenDoesNotAdvance(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	certPEM, _, err := issueClientCert(ca, "node-1")
	if err != nil {
		t.Fatalf("issueClientCert() error = %v", err)
	}
	fp, err := certFingerprintFromPEM(certPEM)
	if err != nil {
		t.Fatalf("certFingerprintFromPEM() error = %v", err)
	}
	now := time.Now()
	st.nodes["node-1"] = &store.Node{ID: "node-1", Name: "worker-1", CertFingerprint: fp, CreatedAt: now, UpdatedAt: now}

	registry := NewRegistry()
	srv := NewServer(ca, st, registry, nil)

	stream := &fakeAgentSessionServer{
		ctx:  ctxWithPeerCert(certPEM),
		recv: make(chan *agentpb.AgentMessage),
		sent: make(chan *agentpb.ControlMessage, 4),
	}

	sessionDone := make(chan error, 1)
	go func() { sessionDone <- srv.Session(stream) }()

	waitForTouchCount(t, st, 1)

	// touchCount must not move here, proving there is no hidden server-side timer.
	time.Sleep(150 * time.Millisecond)
	if _, count := st.touchStats(); count != 1 {
		t.Errorf("touchCount = %d after a silent-but-open stream, want 1 (no touch beyond connect-time without a real Heartbeat frame)", count)
	}

	stream.recvErr = errors.New("connection reset")
	close(stream.recv)
	select {
	case err := <-sessionDone:
		if err != nil {
			t.Logf("session ended: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Session() to return")
	}
}

func waitForTouchCount(t *testing.T, st *fakeEnrollStore, want int) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		if _, count := st.touchStats(); count >= want {
			return
		}
		select {
		case <-deadline:
			_, count := st.touchStats()
			t.Fatalf("timed out waiting for touch count >= %d, got %d", want, count)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestServer_Session_NoPeerInfo_Rejected(t *testing.T) {
	ca, _ := GenerateCA()
	srv := NewServer(ca, newFakeEnrollStore(), NewRegistry(), nil)

	stream := &fakeAgentSessionServer{ctx: context.Background(), recv: make(chan *agentpb.AgentMessage), sent: make(chan *agentpb.ControlMessage, 1)}
	err := srv.Session(stream)
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("Session() error = %v, want codes.Unauthenticated", err)
	}
}

func TestServer_Session_UnknownNode_Rejected(t *testing.T) {
	ca, _ := GenerateCA()
	certPEM, _, err := issueClientCert(ca, "node-ghost")
	if err != nil {
		t.Fatalf("issueClientCert() error = %v", err)
	}
	srv := NewServer(ca, newFakeEnrollStore(), NewRegistry(), nil) // no node saved

	stream := &fakeAgentSessionServer{ctx: ctxWithPeerCert(certPEM), recv: make(chan *agentpb.AgentMessage), sent: make(chan *agentpb.ControlMessage, 1)}
	err = srv.Session(stream)
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("Session() error = %v, want codes.Unauthenticated", err)
	}
}

func TestServer_Session_FingerprintMismatch_Rejected(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	certPEM, _, err := issueClientCert(ca, "node-1")
	if err != nil {
		t.Fatalf("issueClientCert() error = %v", err)
	}
	now := time.Now()
	// The stored fingerprint doesn't match this certificate at all: a
	// different certificate must have been issued for this node ID at
	// some point, or the record was tampered with.
	st.nodes["node-1"] = &store.Node{ID: "node-1", Name: "worker-1", CertFingerprint: "deadbeef", CreatedAt: now, UpdatedAt: now}
	srv := NewServer(ca, st, NewRegistry(), nil)

	stream := &fakeAgentSessionServer{ctx: ctxWithPeerCert(certPEM), recv: make(chan *agentpb.AgentMessage), sent: make(chan *agentpb.ControlMessage, 1)}
	err = srv.Session(stream)
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("Session() error = %v, want codes.Unauthenticated", err)
	}
}

func (f *fakeEnrollStore) ReleaseNodeJoinToken(_ context.Context, id string) error {
	for _, t := range f.tokens {
		if t.ID == id {
			t.UsedAt = nil
		}
	}
	return nil
}

func TestServer_Enroll_NameCollisionDoesNotBurnToken(t *testing.T) {
	ca, _ := GenerateCA()
	st := newFakeEnrollStore()
	seedJoinToken(st, "token-1", time.Hour)
	seedJoinToken(st, "token-2", time.Hour)
	srv := NewServer(ca, st, NewRegistry(), nil)
	ctx := context.Background()

	if _, err := srv.Enroll(ctx, &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "token-1", NodeName: "worker-1"}); err != nil {
		t.Fatalf("first Enroll() error = %v", err)
	}
	if _, err := srv.Enroll(ctx, &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "token-2", NodeName: "worker-1"}); status.Code(err) != codes.AlreadyExists {
		t.Fatalf("want AlreadyExists, got %v", err)
	}
	if _, err := srv.Enroll(ctx, &agentpb.EnrollRequest{CsrDer: mustCSR(t), JoinToken: "token-2", NodeName: "worker-2"}); err != nil {
		t.Fatalf("the token must still work after a name collision: %v", err)
	}
}
