package api

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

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
	// A key still at its default keeps the boot value, so WithPreviewLimits stays honored.
	if rt.runtimeSettings != nil {
		if rt.runtimeSettings.Source(ctx, runtimesettings.KeyPreviewMaxPerApp) != runtimesettings.SourceDefault {
			l.MaxPerApp = previewCapOrDefault(rt.runtimeSettings.Int(ctx, runtimesettings.KeyPreviewMaxPerApp), runtimesettings.KeyPreviewMaxPerApp)
		}
		if rt.runtimeSettings.Source(ctx, runtimesettings.KeyPreviewMaxTotal) != runtimesettings.SourceDefault {
			l.MaxTotal = previewCapOrDefault(rt.runtimeSettings.Int(ctx, runtimesettings.KeyPreviewMaxTotal), runtimesettings.KeyPreviewMaxTotal)
		}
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

// previewCapOrDefault keeps a negative env seed from reading as "no cap"; 0 stays the explicit no-cap value.
func previewCapOrDefault(n int, key string) int {
	if n < 0 {
		return runtimesettings.LimitDefault(key)
	}
	return n
}

var warnedPreviewTriggerMode sync.Map

// previewTriggerMessage is why the live trigger mode and the label gate skip a pull request event, or "" to go ahead.
// The label list is built once so a "labeled" delivery of the trigger label builds in label mode.
func (rt *Router) previewTriggerMessage(ctx context.Context, s store.PreviewAppSettings, ev webhook.PullRequestEvent) string {
	labels := previewEffectiveLabels(s)
	if rt.runtimeSettings == nil {
		return previewLabelsGateMessage(labels, ev)
	}
	mode := rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewTriggerMode)
	switch mode {
	case runtimesettings.PreviewTriggerManual:
		return fmt.Sprintf("ignored: previews are manual on this control plane (setting %s), pull request #%d needs a manual preview\n", runtimesettings.KeyPreviewTriggerMode, ev.Number)
	case runtimesettings.PreviewTriggerLabel:
		if len(labels) == 0 {
			labels = []string{rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewTriggerLabel)}
		}
	case runtimesettings.PreviewTriggerAll:
	default:
		// An unknown value is treated as the registered default, once logged.
		if _, seen := warnedPreviewTriggerMode.LoadOrStore(mode, struct{}{}); !seen {
			slog.Warn("preview trigger mode is not recognized, using all", slog.String("key", runtimesettings.KeyPreviewTriggerMode), slog.String("value", mode))
		}
	}
	return previewLabelsGateMessage(labels, ev)
}
