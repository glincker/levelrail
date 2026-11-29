package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type failingResolver struct{}

func (failingResolver) ResolveImage(context.Context, string, *docker.RegistryAuth, bool) (docker.ResolvedImage, error) {
	return docker.ResolvedImage{}, errors.New("registry boom")
}

type captureSink struct{ steps []store.DeployTraceStep }

func (c *captureSink) SaveDeployTraceStep(_ context.Context, s store.DeployTraceStep) error {
	c.steps = append(c.steps, s)
	return nil
}

func TestResolveCreateImageFailureIsAWarningWithReason(t *testing.T) {
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), imageResolver: failingResolver{}}
	desired := store.DesiredService{Name: "web", Image: "nginx:1"}
	res, tr := rt.resolveCreateImage(context.Background(), &desired)
	if res.Image != "nginx:1" || desired.Image != "nginx:1" {
		t.Fatalf("image changed to %q, want it deployed unresolved", res.Image)
	}
	sink := &captureSink{}
	tr.Flush(context.Background(), sink, "dep_1", "web")
	var got *store.DeployTraceStep
	for i := range sink.steps {
		if sink.steps[i].Step == "resolve_digest" {
			got = &sink.steps[i]
		}
	}
	if got == nil {
		t.Fatal("no resolve_digest step recorded")
	}
	if got.Status != store.TraceStatusWarning || got.Reason != "DigestResolveFailed" {
		t.Errorf("step = %s/%s, want warning/DigestResolveFailed", got.Status, got.Reason)
	}
	if !strings.Contains(got.Detail, "registry boom") {
		t.Errorf("detail %q does not carry the reason", got.Detail)
	}
}
