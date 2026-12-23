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

func previewTestSettings(env map[string]string) *runtimesettings.Service {
	return runtimesettings.New(nil, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
}

func TestPreviewLabelModeBuildsWhenTriggerLabelAdded(t *testing.T) {
	rt := &Router{runtimeSettings: previewTestSettings(map[string]string{"APP_PREVIEW_TRIGGER_MODE": "label"})}
	ev := webhook.PullRequestEvent{Number: 4, LabelsKnown: true, Labels: []string{"preview"}, LabelAdded: "preview"}
	if msg := rt.previewTriggerMessage(context.Background(), store.PreviewAppSettings{}, ev); msg != "" {
		t.Fatalf("labeled delivery of the trigger label must build, got %q", msg)
	}
	ev.LabelAdded, ev.Labels = "other", []string{"other"}
	if msg := rt.previewTriggerMessage(context.Background(), store.PreviewAppSettings{}, ev); msg == "" {
		t.Fatal("another label must not build")
	}
}

func TestPreviewLimitsLiveNegativeSeedUsesDefault(t *testing.T) {
	rt := &Router{runtimeSettings: previewTestSettings(map[string]string{
		"APP_PREVIEW_ENV_MAX_PER_APP": "-1", "APP_PREVIEW_ENV_MAX_TOTAL": "-5",
	})}
	l := rt.previewLimitsLive(context.Background(), store.PreviewAppSettings{})
	if l.MaxPerApp != runtimesettings.LimitDefault(runtimesettings.KeyPreviewMaxPerApp) || l.MaxTotal != runtimesettings.LimitDefault(runtimesettings.KeyPreviewMaxTotal) {
		t.Fatalf("negative seeds must fall back to the defaults, got %+v", l)
	}
}
