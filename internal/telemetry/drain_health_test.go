package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDrainHealth_FailsThenRecovers(t *testing.T) {
	broadcaster := NewLogBroadcaster()
	sink := &fakeSink{sendErr: errors.New("telemetry: http drain receiver returned status 401")}
	forwarder := NewDrainForwarder(broadcaster, nil, nil, "test-tag")
	forwarder.buildSink = func(DrainConfig) (DrainSink, error) { return sink, nil }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const id = "service:web"
	go forwarder.forwardOne(ctx, DrainConfig{ResourceID: id}, forwarder.newState(id))
	waitForSubscriber(t, broadcaster, id)

	publish := func() {
		for range drainBatchMaxLines {
			broadcaster.Publish(LogEntry{ResourceID: id, Message: "line"})
		}
	}
	waitHealth := func(ok func(DrainHealth) bool) DrainHealth {
		deadline := time.Now().Add(3 * time.Second)
		for {
			h, _ := forwarder.Health(id)
			if ok(h) {
				return h
			}
			if time.Now().After(deadline) {
				t.Fatalf("health = %+v", h)
			}
			time.Sleep(time.Millisecond)
		}
	}

	publish()
	h := waitHealth(func(h DrainHealth) bool { return h.Failures == 1 })
	if h.DroppedLines != drainBatchMaxLines || h.Failing(3) || !h.Failing(1) || !strings.Contains(h.LastError, "401") {
		t.Fatalf("after one failure: %+v", h)
	}
	sink.mu.Lock()
	sink.sendErr = nil
	sink.mu.Unlock()
	publish()
	h = waitHealth(func(h DrainHealth) bool { return !h.LastSuccessAt.IsZero() })
	if h.Failures != 0 || h.Failing(1) {
		t.Fatalf("after recovery: %+v", h)
	}
}

func TestDrainHealth_UnbuildableSinkIsFailingAndReasonsHideSecrets(t *testing.T) {
	forwarder := NewDrainForwarder(NewLogBroadcaster(), nil, nil, "test-tag")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	state := forwarder.newState("service:web")
	forwarder.forwardOne(ctx, DrainConfig{ResourceID: "service:web", CredentialUnavailable: true}, state)
	if h, _ := forwarder.Health("service:web"); !h.Broken || !h.Failing(100) {
		t.Fatalf("health = %+v, want broken", h)
	}

	leaky := fmt.Errorf("telemetry: http drain request failed: %w",
		&url.Error{Op: "Post", URL: "https://logs.example.com/in?token=sekret", Err: errors.New("boom")})
	for _, got := range []string{drainReason(leaky), safeDrainLogError(leaky)} {
		if strings.Contains(got, "sekret") || strings.Contains(got, "example.com") {
			t.Fatalf("leaked target: %q", got)
		}
	}
}
