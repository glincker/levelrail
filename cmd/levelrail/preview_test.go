package main

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewHost_AddressesTheReleaseNotTheSharedAlias(t *testing.T) {
	svc := &store.DesiredService{Name: "web", AppID: "web"}
	state := &docker.ContainerState{Networks: []docker.ContainerNetwork{{Name: "lr-pn-1", IPAddress: "172.30.0.9"}, {Name: "lr-app-web", IPAddress: "172.20.0.3"}}}
	if got := releaseHost(state, "lr-app-web", svc); got != "172.20.0.3" {
		t.Errorf("host = %q, want the container's own address", got)
	}
	if got := releaseHost(&docker.ContainerState{}, "lr-app-web", svc); got != "web" {
		t.Errorf("host without an address = %q, want the alias", got)
	}
}

type recordingRollouts struct {
	calls int
	err   error
}

func (r *recordingRollouts) RecordRollout(context.Context, string, string, string, string) error {
	r.calls++
	return r.err
}

func (r *recordingRollouts) RecordRolloutFailure(context.Context, string, string, string) error {
	return r.err
}

type recordingNotifier struct{ got [][3]string }

func (n *recordingNotifier) NotifyReady(app, image, runningImageID string) {
	n.got = append(n.got, [3]string{app, image, runningImageID})
}

func TestPreviewRolloutRecorder_NotifiesOnlyWhenServing(t *testing.T) {
	inner := &recordingRollouts{}
	n := &recordingNotifier{}
	rec := previewRolloutRecorder{inner: inner, notify: n}

	if err := rec.RecordRollout(context.Background(), "web", "img:1", store.RolloutStateMismatch, "sha256:x"); err != nil {
		t.Fatal(err)
	}
	if len(n.got) != 0 {
		t.Errorf("mismatch must not trigger a preview, got %v", n.got)
	}
	if err := rec.RecordRollout(context.Background(), "web", "img:1", store.RolloutStateServing, "sha256:x"); err != nil {
		t.Fatal(err)
	}
	if len(n.got) != 1 || n.got[0] != [3]string{"web", "img:1", "sha256:x"} {
		t.Errorf("notified = %v, want web img:1 sha256:x", n.got)
	}
	if inner.calls != 2 {
		t.Errorf("inner calls = %d, want every call forwarded", inner.calls)
	}
}

func TestPreviewRolloutRecorder_InnerErrorStillPropagates(t *testing.T) {
	boom := errors.New("boom")
	rec := previewRolloutRecorder{inner: &recordingRollouts{err: boom}, notify: &recordingNotifier{}}
	if err := rec.RecordRollout(context.Background(), "web", "img:1", store.RolloutStateServing, ""); !errors.Is(err, boom) {
		t.Errorf("err = %v, want boom", err)
	}
}
