package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
)

// wedgedStream is a node whose socket accepts no more bytes: Send blocks
// until released, the way a full TCP window behaves.
type wedgedStream struct {
	release chan struct{}
	recv    chan *agentpb.AgentMessage
}

func (w *wedgedStream) Send(*agentpb.ControlMessage) error { <-w.release; return nil }
func (w *wedgedStream) Recv() (*agentpb.AgentMessage, error) {
	msg, ok := <-w.recv
	if !ok {
		return nil, errors.New("closed")
	}
	return msg, nil
}

// One wedged node must cost its callers at most their own deadline, and must
// not slow calls to another node: no caller waits on the wedged send lock.
func TestMux_WedgedNodeCallsHonorDeadlineAndSpareOtherNodes(t *testing.T) {
	bad := &wedgedStream{release: make(chan struct{}), recv: make(chan *agentpb.AgentMessage)}
	defer close(bad.release)
	badMux := newMux(bad)

	good := newFakeSessionStream()
	goodMux := newMux(good)

	const callers = 8
	const limit = 150 * time.Millisecond
	var wg sync.WaitGroup
	start := time.Now()
	errs := make(chan error, callers)
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			_, err := badMux.Call(ctx, &agentpb.AgentRequest{Op: &agentpb.AgentRequest_Start{Start: &agentpb.StartRequest{Id: "c"}}})
			errs <- err
		}()
	}

	goodDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err := goodMux.Call(ctx, &agentpb.AgentRequest{Op: &agentpb.AgentRequest_Start{Start: &agentpb.StartRequest{Id: "g"}}})
		goodDone <- err
	}()
	id := waitSentRequestID(t, good)
	good.recv <- &agentpb.AgentMessage{Payload: &agentpb.AgentMessage_Response{
		Response: &agentpb.AgentResponse{RequestId: id, Result: &agentpb.AgentResponse_Empty{Empty: &agentpb.Empty{}}},
	}}
	if err := <-goodDone; err != nil {
		t.Fatalf("healthy node call: %v", err)
	}

	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(limit + 2*time.Second):
		t.Fatalf("callers on a wedged node outlived their %v deadline by far (%v)", limit, time.Since(start))
	}
	close(errs)
	for err := range errs {
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("wedged call error = %v, want deadline exceeded", err)
		}
	}
}

// Cancel and GoAway frames carry no caller context; a wedged node must still
// release them within the send bound, and an expired ctx must never send.
func TestMux_WedgedNodeFramesWithoutCallerCtxAreBounded(t *testing.T) {
	t.Setenv(EnvSendTimeout, "150ms")
	bad := &wedgedStream{release: make(chan struct{}), recv: make(chan *agentpb.AgentMessage)}
	defer close(bad.release)
	m := newMux(bad)

	start := time.Now()
	if err := m.sendExecCancel("x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("exec cancel on wedged node = %v, want deadline exceeded", err)
	}
	if err := m.sendBuildCancel("b"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("build cancel on wedged node = %v, want deadline exceeded", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("cancels took %v, want about the send bound", d)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	good := newFakeSessionStream()
	if err := newMux(good).sendFrameCtx(ctx, &agentpb.ControlMessage{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expired ctx send = %v, want canceled", err)
	}
	if len(good.sent) != 0 {
		t.Fatal("a frame was sent on an expired ctx")
	}
}

func TestServer_NotifyShutdownBoundedWithWedgedSessions(t *testing.T) {
	t.Setenv(EnvSendTimeout, "150ms")
	s := &Server{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), sessions: map[string]*liveSession{}}
	var releases []chan struct{}
	for i := range 3 {
		w := &wedgedStream{release: make(chan struct{}), recv: make(chan *agentpb.AgentMessage)}
		releases = append(releases, w.release)
		s.sessions[fmt.Sprintf("n%d", i)] = &liveSession{m: newMux(w)}
	}
	defer func() {
		for _, r := range releases {
			close(r)
		}
	}()
	good := newFakeSessionStream()
	s.sessions["ok"] = &liveSession{m: newMux(good)}

	start := time.Now()
	s.NotifyShutdown()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("NotifyShutdown took %v with 3 wedged sessions, want about one send bound", d)
	}
	if len(good.sent) != 1 {
		t.Fatalf("healthy session got %d frames, want 1", len(good.sent))
	}
}
