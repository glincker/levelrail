package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

type previewSize struct {
	memory string
	cpu    float64
}

// previewSizeProfiles maps a profile name to its ceiling; standard matches the built-in defaults.
var previewSizeProfiles = map[string]previewSize{
	runtimesettings.PreviewSizeSmall:    {"128Mi", 0.1},
	runtimesettings.PreviewSizeStandard: {defaultPreviewMemory, defaultPreviewCPU},
	runtimesettings.PreviewSizeLarge:    {"512Mi", 0.5},
	runtimesettings.PreviewSizeXLarge:   {"1Gi", 1},
}

// previewLimitsLive is previewLimitsFor with the live platform caps; without a settings service the boot values stand.
func (rt *Router) previewLimitsLive(ctx context.Context, s store.PreviewAppSettings) PreviewLimits {
	// ref: eb254a0b8689
	l := rt.previewLimits
	if rt.runtimeSettings != nil {
		l.MaxPerApp = rt.runtimeSettings.Int(ctx, runtimesettings.KeyPreviewMaxPerApp)
		l.MaxTotal = rt.runtimeSettings.Int(ctx, runtimesettings.KeyPreviewMaxTotal)
	}
	if s.MaxPreviews > 0 {
		l.MaxPerApp = s.MaxPreviews
	}
	return l
}

// withPreviewSizeProfile fills the app's empty limits from the live size profile. The standard
// profile changes nothing so APP_PREVIEW_MEMORY and APP_PREVIEW_CPU keep working.
func (rt *Router) withPreviewSizeProfile(ctx context.Context, s store.PreviewAppSettings) store.PreviewAppSettings {
	if rt.runtimeSettings == nil {
		return s
	}
	name := rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewSizeProfile)
	if name == runtimesettings.PreviewSizeStandard {
		return s
	}
	p, ok := previewSizeProfiles[name]
	if !ok {
		return s
	}
	if s.MemoryLimit == "" {
		s.MemoryLimit = p.memory
	}
	if s.CPULimit <= 0 {
		s.CPULimit = p.cpu
	}
	return s
}

// previewTriggerMessage is why the live trigger mode skips a pull request event, or "" to go ahead.
func (rt *Router) previewTriggerMessage(ctx context.Context, s store.PreviewAppSettings, ev webhook.PullRequestEvent) string {
	if rt.runtimeSettings == nil {
		return ""
	}
	switch rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewTriggerMode) {
	case runtimesettings.PreviewTriggerManual:
		return fmt.Sprintf("ignored: previews are manual on this control plane (setting %s), pull request #%d needs a manual preview\n", runtimesettings.KeyPreviewTriggerMode, ev.Number)
	case runtimesettings.PreviewTriggerLabel:
		if len(previewEffectiveLabels(s)) > 0 {
			return ""
		}
		label := rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewTriggerLabel)
		return previewLabelsGateMessage([]string{label}, ev)
	}
	return ""
}
