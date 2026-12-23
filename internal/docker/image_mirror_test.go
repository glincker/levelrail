package docker

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

func TestMirrorOwnCredentialAndLabelTrust(t *testing.T) {
	ctx := registrymirror.WithOverride(context.Background(),
		registrymirror.Mirror{Rules: []string{"docker.io=art.example.com/hub"}}, nil)
	const mirrored = "art.example.com/hub/library/nginx:latest"

	if from, ok := mirrorFrom(ctx, "nginx", &RegistryAuth{Username: "u"}); ok || from != "nginx" {
		t.Errorf("an image with its own login must pull directly, got %q", from)
	}
	if from, ok := mirrorFrom(ctx, "nginx", nil); !ok || from != mirrored {
		t.Errorf("got %q", from)
	}
	if got := requestedImage(ctx, map[string]string{mirrorImageLabel: "nginx"}, mirrored); got != "nginx" {
		t.Errorf("real label ignored: %q", got)
	}
	if got := requestedImage(ctx, map[string]string{mirrorImageLabel: "nginx"}, "evil/app:1"); got != "evil/app:1" {
		t.Errorf("forged label trusted: %q", got)
	}
	if got := requestedImage(context.Background(), map[string]string{mirrorImageLabel: "nginx@sha256:aa"}, "old.example.com/hub/library/nginx@sha256:aa"); got != "nginx@sha256:aa" {
		t.Errorf("same digest must survive a mirror change: %q", got)
	}
	if got := mirrorLabels(map[string]string{mirrorImageLabel: "forged"}, "a", "a")[mirrorImageLabel]; got != "" {
		t.Errorf("supplied label kept: %q", got)
	}
}
