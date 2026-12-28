package main

import (
	"context"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/release"
)

func TestPipelineReleaseBindingMovesReachEventWebhooks(t *testing.T) {
	t.Setenv(release.EnvBindings, "on")
	a, db, _ := seedPipelinePromotion(t)
	var got []string
	a.emitEvent = func(eventType string, _ map[string]any) { got = append(got, eventType) }
	ctx := context.Background()

	src, err := db.GetDesiredService(ctx, "web-staging")
	if err != nil {
		t.Fatal(err)
	}
	_, undo, err := a.bindingPromote(ctx, src, "web-prod")
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	undo()

	want := []string{"release_binding.retargeted", "release_binding.unbound"}
	if !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
}
