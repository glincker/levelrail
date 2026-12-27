// build: a8166647b417

package agent

// Control plane side of the request/response multiplexer over one Session stream, matched by RequestId.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

// sessionStream is the narrow surface mux needs from a Session stream, so tests can fake it.
type sessionStream interface {
	Send(*agentpb.ControlMessage) error
	Recv() (*agentpb.AgentMessage, error)
}

// ErrSessionClosed is returned by mux.Call once the underlying stream
// has ended, for any pending or future call.
var ErrSessionClosed = errors.New("agent: session closed")

// ErrReplyLost marks a failure after the request may have reached the agent, so its outcome is unknown.
var ErrReplyLost = errors.New("agent: reply lost")

type replyLost struct{ error }

func (e replyLost) Unwrap() error        { return e.error }
func (e replyLost) Is(target error) bool { return target == ErrReplyLost }

// ReplyLost tags err as ErrReplyLost without changing its message.
func ReplyLost(err error) error { return replyLost{err} }

// Events are dropped, not blocked on, when a watcher is full: recvLoop reads every frame, and blocking would stall the stream.
const eventChanBuffer = 64

// execChunkBytes bounds one exec data frame's payload (stdout or stdin).
const execChunkBytes = 32 << 10

// Exec data frames are flow-controlled, never dropped: a dropped exec frame silently corrupts a dump.
// Each side may have at most execWindowFrames unacknowledged frames in flight.
const execWindowFrames = 64

// execCreditBatch is how many consumed frames accumulate before a
// receiver refunds them, halving credit-frame chatter while still
// refunding well before the sender's window runs dry.
const execCreditBatch = execWindowFrames / 2

// ErrExecWindowViolated fails one exec whose peer exceeded its window; blocking recvLoop would stall the session.
var ErrExecWindowViolated = errors.New("agent: exec peer exceeded its flow-control window")

// Builds use exec's windowing with larger frames, since a build moves whole source trees and image tars.
const (
	buildChunkBytes   = 64 << 10
	buildWindowFrames = 64
	buildCreditBatch  = buildWindowFrames / 2
)

// ErrBuildWindowViolated ends a dispatched build whose peer sent more
// unacknowledged data frames than buildWindowFrames allows, for the same
// reason ErrExecWindowViolated ends an exec.
var ErrBuildWindowViolated = errors.New("agent: build peer exceeded its flow-control window")

// mux matches AgentRequest/AgentResponse pairs by RequestId and fans out unprompted ProxiedEvent frames to watchers.
// A single recvLoop goroutine owns Recv, since a gRPC stream is not safe for concurrent Recv.
type mux struct {
	stream sessionStream

	// decorate adds per request fields just before a request is sent.
	decorate func(context.Context, *agentpb.AgentRequest)

	// sendSem serializes sends like a mutex but lets a caller give up on its deadline.
	sendSem chan struct{}

	mu       sync.Mutex
	pending  map[string]chan *agentpb.AgentResponse // nil once closed
	watchers map[string]chan *agentpb.ProxiedEvent  // nil once closed
	execs    map[string]*execSub                    // nil once closed
	builds   map[string]*buildSub                   // nil once closed
	// buildDone holds builds whose terminal frame was already accepted, so a replay is dropped.
	buildDone map[string]bool
	err       error // set once, right before the maps above are nilled

	closed chan struct{}

	slow slowState

	// onHeartbeat runs on recvLoop for every heartbeat frame, so it must not block.
	onHeartbeat func()

	// onGPU, if set, receives each GPUReport frame. Same set-before-recvLoop
	// and must-not-block rules as onHeartbeat.
	onGPU func(*agentpb.GPUReport)

	onHello func(*agentpb.AgentInfo)

	onHostReport func(*agentpb.HostReport)
	onRenewal    func(*agentpb.RenewalReport)
	onOnboarding func(*agentpb.OnboardingReport)
}

// frameSub delivers one multi-frame operation's frames. Only recvLoop closes its channels, so callers must not.
type frameSub[T any] struct {
	out    chan T
	credit chan uint32

	mu  sync.Mutex
	err error
}

func (s *frameSub[T]) fail(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.mu.Unlock()
}

func (s *frameSub[T]) failure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

type (
	execSub  = frameSub[*agentpb.ExecOutput]
	buildSub = frameSub[*agentpb.BuildOutput]
)

// newMux starts dispatching stream immediately (recvLoop runs in its own
// goroutine from this call onward).
func newMux(stream sessionStream) *mux {
	return newMuxWithHandlers(stream, muxHandlers{})
}

// muxHandlers are optional callbacks for unprompted agent frames. They run
// on recvLoop and must not block.
type muxHandlers struct {
	gpu        func(*agentpb.GPUReport)
	heartbeat  func()
	hello      func(*agentpb.AgentInfo)
	hostReport func(*agentpb.HostReport)
	renewal    func(*agentpb.RenewalReport)
	onboarding func(*agentpb.OnboardingReport)
}

// newMuxWithHandlers is newMux plus h. They are passed here, before
// recvLoop starts, to avoid racing recvLoop reading them.
func newMuxWithHandlers(stream sessionStream, h muxHandlers) *mux {
	m := &mux{
		stream:    stream,
		sendSem:   make(chan struct{}, 1),
		pending:   make(map[string]chan *agentpb.AgentResponse),
		watchers:  make(map[string]chan *agentpb.ProxiedEvent),
		execs:     make(map[string]*execSub),
		builds:    make(map[string]*buildSub),
		buildDone: make(map[string]bool),
		closed:    make(chan struct{}),
	}
	m.onHeartbeat = h.heartbeat
	m.onGPU = h.gpu
	m.onHello = h.hello
	m.onHostReport = h.hostReport
	m.onRenewal = h.renewal
	m.onOnboarding = h.onboarding
	go m.recvLoop()
	return m
}

func (m *mux) recvLoop() {
	for {
		msg, err := m.stream.Recv()
		if err != nil {
			m.shutdown(err)
			return
		}
		switch p := msg.GetPayload().(type) {
		case *agentpb.AgentMessage_Response:
			m.deliver(p.Response)
		case *agentpb.AgentMessage_Event:
			m.deliverEvent(p.Event)
		case *agentpb.AgentMessage_ExecOutput:
			m.deliverExecOutput(p.ExecOutput)
		case *agentpb.AgentMessage_ExecCredit:
			m.deliverExecCredit(p.ExecCredit)
		case *agentpb.AgentMessage_BuildOutput:
			m.deliverBuildOutput(p.BuildOutput)
		case *agentpb.AgentMessage_BuildCredit:
			m.deliverBuildCredit(p.BuildCredit)
		case *agentpb.AgentMessage_Heartbeat:
			if m.onHeartbeat != nil {
				m.onHeartbeat()
			}
		case *agentpb.AgentMessage_GpuReport:
			if m.onGPU != nil {
				m.onGPU(p.GpuReport)
			}
		case *agentpb.AgentMessage_Hello:
			if m.onHello != nil {
				m.onHello(p.Hello)
			}
		case *agentpb.AgentMessage_HostReport:
			if m.onHostReport != nil {
				m.onHostReport(p.HostReport)
			}
		case *agentpb.AgentMessage_Renewal:
			if m.onRenewal != nil {
				m.onRenewal(p.Renewal)
			}
		case *agentpb.AgentMessage_Onboarding:
			if m.onOnboarding != nil {
				m.onOnboarding(p.Onboarding)
			}
		}
	}
}

func (m *mux) deliverEvent(ev *agentpb.ProxiedEvent) {
	m.mu.Lock()
	ch, ok := m.watchers[ev.GetWatchId()]
	m.mu.Unlock()
	if !ok {
		// No subscriber for this watch_id (never subscribed, or already
		// unsubscribed): dropped, the same "nobody's waiting" handling
		// deliver already applies to a stray AgentResponse.
		return
	}
	select {
	case ch <- ev:
	default:
		// Full buffer: drop rather than block recvLoop, per
		// eventChanBuffer's own doc comment.
	}
}

// subscribe returns nil once the mux is closed, so a racing caller gets a clear signal, not a channel that never fires.
func (m *mux) subscribe(watchID string) chan *agentpb.ProxiedEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.watchers == nil {
		return nil
	}
	ch := make(chan *agentpb.ProxiedEvent, eventChanBuffer)
	m.watchers[watchID] = ch
	return ch
}

// unsubscribe removes and closes watchID's event channel, if it still
// exists (a mux shutdown may have already closed and removed it).
func (m *mux) unsubscribe(watchID string) {
	m.mu.Lock()
	ch, ok := m.watchers[watchID]
	if ok {
		delete(m.watchers, watchID)
	}
	m.mu.Unlock()
	if ok {
		close(ch)
	}
}

// Channels are sized a frame past the flow-control window, so the terminal frame never blocks recvLoop.
func (m *mux) subscribeExec(execID string) *execSub {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.execs == nil {
		return nil
	}
	sub := &execSub{
		out:    make(chan *agentpb.ExecOutput, execWindowFrames+1),
		credit: make(chan uint32, execWindowFrames+1),
	}
	m.execs[execID] = sub
	return sub
}

// unsubscribeExec does not close channels: recvLoop may be mid-send, so the caller wakes its own reader instead.
func (m *mux) unsubscribeExec(execID string) {
	m.mu.Lock()
	delete(m.execs, execID)
	m.mu.Unlock()
}

func (m *mux) execSubscription(execID string) *execSub {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.execs[execID]
}

func (m *mux) deliverExecOutput(out *agentpb.ExecOutput) {
	sub := m.execSubscription(out.GetExecId())
	if sub == nil {
		return
	}
	select {
	case sub.out <- out:
	default:
		m.failExec(out.GetExecId(), ErrExecWindowViolated)
	}
}

func (m *mux) deliverExecCredit(credit *agentpb.ExecCredit) {
	sub := m.execSubscription(credit.GetExecId())
	if sub == nil {
		return
	}
	select {
	case sub.credit <- credit.GetFrames():
	default:
		m.failExec(credit.GetExecId(), ErrExecWindowViolated)
	}
}

// failExec ends execID's stream with err. Only ever called from
// recvLoop, which is why closing the channels here is safe.
func (m *mux) failExec(execID string, err error) {
	m.mu.Lock()
	sub, ok := m.execs[execID]
	if ok {
		delete(m.execs, execID)
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	sub.fail(err)
	close(sub.out)
	close(sub.credit)
}

// subscribeBuild is subscribeExec's shape, sized a frame past the flow-control window for the same reason.
func (m *mux) subscribeBuild(buildID string) *buildSub {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.builds == nil {
		return nil
	}
	sub := &buildSub{
		out:    make(chan *agentpb.BuildOutput, buildWindowFrames+1),
		credit: make(chan uint32, buildWindowFrames+1),
	}
	m.builds[buildID] = sub
	return sub
}

// unsubscribeBuild stops delivering buildID's frames, deliberately
// without closing its channels: see unsubscribeExec for why.
func (m *mux) unsubscribeBuild(buildID string) {
	m.mu.Lock()
	delete(m.builds, buildID)
	delete(m.buildDone, buildID)
	m.mu.Unlock()
}

func (m *mux) buildSubscription(buildID string) *buildSub {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.builds[buildID]
}

// acceptBuildFrame admits a frame only for a build this session was asked to run, and
// admits one terminal frame per build; anything else is handled like an unknown build.
func (m *mux) acceptBuildFrame(out *agentpb.BuildOutput) *buildSub {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := out.GetBuildId()
	sub := m.builds[id]
	if sub == nil || m.buildDone[id] {
		return nil
	}
	switch out.GetFrame().(type) {
	case *agentpb.BuildOutput_Done, *agentpb.BuildOutput_Failure:
		m.buildDone[id] = true
	}
	return sub
}

func (m *mux) deliverBuildOutput(out *agentpb.BuildOutput) {
	sub := m.acceptBuildFrame(out)
	if sub == nil {
		return
	}
	select {
	case sub.out <- out:
	default:
		m.failBuild(out.GetBuildId(), ErrBuildWindowViolated)
	}
}

func (m *mux) deliverBuildCredit(credit *agentpb.BuildCredit) {
	sub := m.buildSubscription(credit.GetBuildId())
	if sub == nil {
		return
	}
	select {
	case sub.credit <- credit.GetFrames():
	default:
		m.failBuild(credit.GetBuildId(), ErrBuildWindowViolated)
	}
}

// failBuild ends buildID's stream with err. Only ever called from
// recvLoop, which is why closing the channels here is safe.
func (m *mux) failBuild(buildID string, err error) {
	m.mu.Lock()
	sub, ok := m.builds[buildID]
	if ok {
		delete(m.builds, buildID)
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	sub.fail(err)
	close(sub.out)
	close(sub.credit)
}

func (m *mux) sendBuildInput(in *agentpb.BuildInput) error {
	return m.sendFrame(&agentpb.ControlMessage{Payload: &agentpb.ControlMessage_BuildInput{BuildInput: in}})
}

func (m *mux) sendBuildCancel(buildID string) error {
	return m.sendFrame(&agentpb.ControlMessage{Payload: &agentpb.ControlMessage_BuildCancel{
		BuildCancel: &agentpb.BuildCancel{BuildId: buildID},
	}})
}

func (m *mux) sendBuildCredit(buildID string, frames uint32) error {
	return m.sendFrame(&agentpb.ControlMessage{Payload: &agentpb.ControlMessage_BuildCredit{
		BuildCredit: &agentpb.BuildCredit{BuildId: buildID, Frames: frames},
	}})
}

// sendFrame writes one ControlMessage down the stream, serialized
// against every other writer (a gRPC stream is not safe for concurrent
// Send calls).
func (m *mux) sendFrame(msg *agentpb.ControlMessage) error {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout())
	defer cancel()
	return m.sendFrameCtx(ctx, msg)
}

// EnvSendTimeout bounds frames sent without a caller context (cancels, credits, GoAway).
const EnvSendTimeout = "APP_AGENT_SEND_TIMEOUT"

// defaultSendTimeout only seeds the bound; the env value wins.
const defaultSendTimeout = 10 * time.Second

func sendTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv(EnvSendTimeout)); err == nil && d > 0 {
		return d
	}
	return defaultSendTimeout
}

// sendFrameCtx stops waiting at ctx's end, so a wedged node (a full socket
// buffer) costs a caller its own deadline instead of pinning its worker.
func (m *mux) sendFrameCtx(ctx context.Context, msg *agentpb.ControlMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case m.sendSem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-m.closed:
		return fmt.Errorf("%w: %w", ErrSessionClosed, m.err)
	}
	done := make(chan error, 1)
	go func() {
		err := m.stream.Send(msg)
		<-m.sendSem
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			return ReplyLost(fmt.Errorf("agent: send frame: %w", err))
		}
		return nil
	case <-ctx.Done():
		return ReplyLost(ctx.Err())
	case <-m.closed:
		return ReplyLost(fmt.Errorf("%w: %w", ErrSessionClosed, m.err))
	}
}

func (m *mux) sendExecInput(in *agentpb.ExecInput) error {
	return m.sendFrame(&agentpb.ControlMessage{Payload: &agentpb.ControlMessage_ExecInput{ExecInput: in}})
}

func (m *mux) sendExecCancel(execID string) error {
	return m.sendFrame(&agentpb.ControlMessage{Payload: &agentpb.ControlMessage_ExecCancel{
		ExecCancel: &agentpb.ExecCancel{ExecId: execID},
	}})
}

func (m *mux) sendExecResize(execID string, size docker.TTYSize) error {
	return m.sendFrame(&agentpb.ControlMessage{Payload: &agentpb.ControlMessage_ExecResize{
		ExecResize: &agentpb.ExecResize{ExecId: execID, Rows: uint32(size.Rows), Cols: uint32(size.Cols)},
	}})
}

func (m *mux) sendExecCredit(execID string, frames uint32) error {
	return m.sendFrame(&agentpb.ControlMessage{Payload: &agentpb.ControlMessage_ExecCredit{
		ExecCredit: &agentpb.ExecCredit{ExecId: execID, Frames: frames},
	}})
}

func (m *mux) deliver(resp *agentpb.AgentResponse) {
	m.mu.Lock()
	ch, ok := m.pending[resp.GetRequestId()]
	if ok {
		delete(m.pending, resp.GetRequestId())
	}
	m.mu.Unlock()
	if ok {
		ch <- resp
	}
	// An unknown request_id (no ok) is a response for a call this mux
	// already gave up waiting on (ctx cancelled, most likely): dropped,
	// not an error, since there is no one left to deliver it to.
}

// shutdown ends pending calls and subscriptions with err and marks the mux closed. It is idempotent.
func (m *mux) shutdown(err error) {
	m.mu.Lock()
	if m.pending == nil {
		m.mu.Unlock()
		return
	}
	pending := m.pending
	watchers := m.watchers
	execs := m.execs
	builds := m.builds
	m.pending = nil
	m.watchers = nil
	m.execs = nil
	m.builds = nil
	m.err = err
	m.mu.Unlock()

	for _, ch := range pending {
		close(ch)
	}
	for _, ch := range watchers {
		close(ch)
	}
	for _, sub := range execs {
		sub.fail(fmt.Errorf("%w: %v", ErrSessionClosed, err)) //nolint:errorlint // %v keeps io.EOF out of the chain so a dropped session never looks like a clean end
		close(sub.out)
		close(sub.credit)
	}
	for _, sub := range builds {
		sub.fail(fmt.Errorf("%w: %v", ErrSessionClosed, err)) //nolint:errorlint // %v keeps io.EOF out of the chain so a dropped session never looks like a clean end
		close(sub.out)
		close(sub.credit)
	}
	close(m.closed)
}

// CallWithID lets the caller pick the RequestId, so an exec can subscribe to its output before sending the request.
// A response error comes back as a plain error, not %w-wrapped, since nothing meaningful crosses the RPC boundary.
func (m *mux) CallWithID(ctx context.Context, id string, req *agentpb.AgentRequest) (*agentpb.AgentResponse, error) {
	req.RequestId = id
	if m.decorate != nil {
		m.decorate(ctx, req)
	}
	if bulkTransfer(req) {
		m.slow.bulk.Add(1)
		defer m.slow.bulk.Add(-1)
	}

	ch := make(chan *agentpb.AgentResponse, 1)
	m.mu.Lock()
	if m.pending == nil {
		sessionErr := m.err
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: %w", ErrSessionClosed, sessionErr)
	}
	m.pending[id] = ch
	m.mu.Unlock()

	if sendErr := m.sendFrameCtx(ctx, &agentpb.ControlMessage{Payload: &agentpb.ControlMessage_Request{Request: req}}); sendErr != nil {
		m.mu.Lock()
		delete(m.pending, id)
		m.mu.Unlock()
		return nil, sendErr
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, ReplyLost(fmt.Errorf("%w: %w", ErrSessionClosed, m.err))
		}
		if resp.GetError() != "" {
			return nil, errors.New(resp.GetError())
		}
		return resp, nil
	case <-ctx.Done():
		m.mu.Lock()
		delete(m.pending, id)
		m.mu.Unlock()
		return nil, ReplyLost(ctx.Err())
	case <-m.closed:
		return nil, ReplyLost(fmt.Errorf("%w: %w", ErrSessionClosed, m.err))
	}
}

func randomRequestID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("agent: generate request id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
