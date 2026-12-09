package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

// answeringStream is a healthy node; with hung set it takes requests and never replies.
type answeringStream struct {
	hung bool
	recv chan *agentpb.AgentMessage
}

func (a *answeringStream) Send(m *agentpb.ControlMessage) error {
	if !a.hung {
		a.recv <- &agentpb.AgentMessage{Payload: &agentpb.AgentMessage_Response{Response: &agentpb.AgentResponse{RequestId: m.GetRequest().GetRequestId()}}}
	}
	return nil
}

func (a *answeringStream) Recv() (*agentpb.AgentMessage, error) {
	msg, ok := <-a.recv
	if !ok {
		return nil, errors.New("closed")
	}
	return msg, nil
}

func TestCallBounds_HungNodeCostsOneTimeoutAndSparesOthers(t *testing.T) {
	t.Setenv(EnvReadTimeout, "100ms")
	t.Setenv(EnvCallTimeout, "100ms")
	t.Setenv(EnvSlowRetry, "1h")
	hung := newGRPCTransport(newMux(&answeringStream{hung: true, recv: make(chan *agentpb.AgentMessage)}))
	healthy := newGRPCTransport(newMux(&answeringStream{recv: make(chan *agentpb.AgentMessage, 64)}))

	start := time.Now()
	for i := range 50 {
		if _, err := hung.ListByPrefix(context.Background(), "a-"); !errors.Is(err, ErrNodeSlow) {
			t.Fatalf("call %d on hung node: %v, want ErrNodeSlow", i, err)
		}
		if _, err := healthy.ListByPrefix(context.Background(), "a-"); err != nil {
			t.Fatalf("healthy node: %v", err)
		}
	}
	if err := hung.UpdateResources(context.Background(), "c", docker.Resources{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("write with no caller deadline: %v, want the fallback deadline", err)
	}
	if got := time.Since(start); got > 2*time.Second {
		t.Fatalf("100 reads took %v, want about one timeout", got)
	}
	if _, slow := hung.SlowSince(); !slow {
		t.Error("hung node not reported slow")
	}
	if _, slow := healthy.SlowSince(); slow {
		t.Error("healthy node reported slow")
	}
}

// flakyStream answers every request except while hang is set.
type flakyStream struct {
	hang atomic.Bool
	recv chan *agentpb.AgentMessage
}

func (f *flakyStream) Send(m *agentpb.ControlMessage) error {
	if !f.hang.Load() {
		f.recv <- &agentpb.AgentMessage{Payload: &agentpb.AgentMessage_Response{Response: &agentpb.AgentResponse{RequestId: m.GetRequest().GetRequestId()}}}
	}
	return nil
}

func (f *flakyStream) Recv() (*agentpb.AgentMessage, error) {
	msg, ok := <-f.recv
	if !ok {
		return nil, errors.New("closed")
	}
	return msg, nil
}

func TestCallBounds_OneSlowReadDoesNotTripTheNode(t *testing.T) {
	SetCallBoundsSource(func() CallBounds { return CallBounds{Read: 50 * time.Millisecond, SlowRetry: time.Hour, TripAfter: 3} })
	defer SetCallBoundsSource(nil)
	s := &flakyStream{recv: make(chan *agentpb.AgentMessage, 64)}
	tr := newGRPCTransport(newMux(s))
	ctx := context.Background()
	for range 2 {
		s.hang.Store(true)
		if _, err := tr.ListByPrefix(ctx, "a-"); !errors.Is(err, ErrNodeSlow) {
			t.Fatalf("timed out read: %v, want ErrNodeSlow", err)
		}
		if _, slow := tr.SlowSince(); slow {
			t.Fatal("node tripped below the trip count")
		}
		s.hang.Store(false)
		if _, err := tr.ListByPrefix(ctx, "a-"); err != nil {
			t.Fatalf("read after recovery: %v", err)
		}
	}
	// The source applies live: one miss trips once the count drops to 1.
	SetCallBoundsSource(func() CallBounds { return CallBounds{Read: 50 * time.Millisecond, SlowRetry: time.Hour, TripAfter: 1} })
	s.hang.Store(true)
	_, _ = tr.ListByPrefix(ctx, "a-")
	if _, slow := tr.SlowSince(); !slow {
		t.Fatal("node not tripped at a trip count of 1")
	}
}

func TestCallBounds_TimeoutsDuringBulkTransferDoNotTrip(t *testing.T) {
	SetCallBoundsSource(func() CallBounds { return CallBounds{Read: 20 * time.Millisecond, SlowRetry: time.Hour, TripAfter: 1} })
	defer SetCallBoundsSource(nil)
	s := &flakyStream{recv: make(chan *agentpb.AgentMessage, 64)}
	s.hang.Store(true)
	m := newMux(s)
	tr := newGRPCTransport(m)
	m.slow.bulk.Add(1)
	for range 5 {
		_, _ = tr.ListByPrefix(context.Background(), "a-")
	}
	if _, slow := tr.SlowSince(); slow {
		t.Fatal("node tripped while a pull was in flight")
	}
	if quickRead(&agentpb.AgentRequest{Op: &agentpb.AgentRequest_Stats{}}) {
		t.Fatal("Stats counted as a quick read")
	}
	if !bulkTransfer(&agentpb.AgentRequest{Op: &agentpb.AgentRequest_PullImage{}}) {
		t.Fatal("PullImage not counted as a bulk transfer")
	}
}
