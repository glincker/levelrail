package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/monitor"
)

func TestMonitorProbeOlderAgentUnsupported(t *testing.T) {
	tr := newGRPCTransportWithCaps(nil, &capSet{})
	if _, err := tr.ProbeMonitor(context.Background(), monitor.Monitor{Kind: monitor.KindTCP}, 0); !errors.Is(err, monitor.ErrLocationUnsupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestMonitorProbeRefusals(t *testing.T) {
	for name, req := range map[string]*agentpb.MonitorProbeRequest{
		"kind":        {Kind: "dns", Host: "example.com"},
		"scheme":      {Kind: "http", Url: "file:///etc/hosts", Method: "GET"},
		"method":      {Kind: "http", Url: "http://example.com", Method: "DELETE"},
		"port":        {Kind: "tcp", Host: "example.com"},
		"expectation": {Kind: "tcp", Host: "example.com", Port: 80, Expect: make([]*agentpb.MonitorStatusRange, maxMonitorExpect+1)},
	} {
		if _, err := executeMonitorProbe(context.Background(), req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	got, err := executeMonitorProbe(context.Background(), &agentpb.MonitorProbeRequest{Kind: "tcp", Host: "169.254.169.254", Port: 80})
	if err != nil || got.GetOk() || got.GetReason() != monitor.ReasonBlocked {
		t.Fatalf("metadata target: %v %v", got, err)
	}
}

func TestMonitorProbeSlotWaitsForDeadline(t *testing.T) {
	slots := make(chan struct{}, 1)
	slots <- struct{}{}
	go func() { time.Sleep(20 * time.Millisecond); <-slots }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := acquireProbeSlot(ctx, slots, time.Second); err != nil {
		t.Fatalf("freed slot: %v", err)
	}
	short, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if err := acquireProbeSlot(short, slots, time.Second); !errors.Is(err, errMonitorProbeBusy) {
		t.Fatalf("full slots: %v", err)
	}
}

func TestMonitorProbeCheckerReused(t *testing.T) {
	cfg := monitor.Config{MaxRedirects: 3}
	first := monitorChecker(cfg)
	if second := monitorChecker(cfg); second != first {
		t.Fatal("checker rebuilt per probe")
	}
}
