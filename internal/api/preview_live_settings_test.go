package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

func TestPreviewSizeProfileFillsOnlyEmptyLimits(t *testing.T) {
	rt := &Router{}
	in := store.PreviewAppSettings{MemoryLimit: "300Mi"}
	if got := rt.withPreviewSizeProfile(context.Background(), in); got.MemoryLimit != in.MemoryLimit {
		t.Fatalf("no settings service must leave the policy alone, got %+v", got)
	}
	p := previewSizeProfiles[runtimesettings.PreviewSizeSmall]
	if p.memory != "128Mi" || p.cpu != 0.1 {
		t.Fatalf("small profile = %+v", p)
	}
	std := previewSizeProfiles[runtimesettings.PreviewSizeStandard]
	if std.memory != defaultPreviewMemory || std.cpu != defaultPreviewCPU {
		t.Fatalf("standard profile must match the built-in defaults, got %+v", std)
	}
}

func TestPreviewTriggerMessageWithoutSettingsAllows(t *testing.T) {
	rt := &Router{}
	if msg := rt.previewTriggerMessage(context.Background(), store.PreviewAppSettings{}, webhook.PullRequestEvent{Number: 3}); msg != "" {
		t.Fatalf("got %q", msg)
	}
	if l := rt.previewLimitsLive(context.Background(), store.PreviewAppSettings{MaxPreviews: 2}); l.MaxPerApp != 2 {
		t.Fatalf("per app cap = %d", l.MaxPerApp)
	}
}
