package runtimesettings

import (
	"fmt"
	"strings"
)

// Preview environment behavior: when a pull request earns a preview, how many an app may hold, and how big they are.
const (
	KeyPreviewTriggerMode  = "preview.trigger_mode"
	KeyPreviewTriggerLabel = "preview.trigger_label"
	KeyPreviewMaxPerApp    = "preview.env_max_per_app"
	KeyPreviewMaxTotal     = "preview.env_max_total"
	KeyPreviewSizeProfile  = "preview.size_profile"
	KeyPreviewNoindex      = "deploy.preview_noindex"
)

// Preview trigger modes and size profiles accepted by the settings.
const (
	PreviewTriggerAll    = "all"
	PreviewTriggerLabel  = "label"
	PreviewTriggerManual = "manual"

	PreviewSizeSmall    = "small"
	PreviewSizeStandard = "standard"
	PreviewSizeLarge    = "large"
	PreviewSizeXLarge   = "xlarge"
)

// previewCapCeiling bounds the cap settings so a typo cannot ask for an absurd count.
const previewCapCeiling = 1000

func init() {
	// ref: 3bc8ec9fd9a3
	Register(Definition{
		Key: KeyPreviewTriggerMode, Category: CategoryDeploys, Kind: KindString, Default: PreviewTriggerAll, Env: "APP_PREVIEW_TRIGGER_MODE", Apply: ApplyLive,
		AllowedStrings: []string{PreviewTriggerAll, PreviewTriggerLabel, PreviewTriggerManual},
		CheckValue:     oneOfCheck(PreviewTriggerAll, PreviewTriggerLabel, PreviewTriggerManual),
		Title:          "Previews: trigger mode",
		Description:    "When a pull request event builds a preview: all (every pull request), label (only pull requests carrying the preview label, unless the app sets its own labels; on providers that do not report labels every pull request builds) or manual (never from events, only from a button or the API). Closing a pull request still removes its preview. Read on every pull request event.",
	})
	Register(Definition{
		Key: KeyPreviewTriggerLabel, Category: CategoryDeploys, Kind: KindString, Default: "preview", Env: "APP_PREVIEW_TRIGGER_LABEL", Apply: ApplyLive,
		CheckValue: func(c string) error {
			if strings.TrimSpace(c) == "" || len(c) > 100 {
				return fmt.Errorf("label must be 1 to 100 characters")
			}
			return nil
		},
		Title:       "Previews: trigger label",
		Description: "The pull request label that requests a preview when the trigger mode is label. An app's own label list wins over it.",
	})
	registerLimit(Definition{
		Key: KeyPreviewMaxPerApp, Category: CategoryDeploys, Default: "10", Env: "APP_PREVIEW_ENV_MAX_PER_APP", Apply: ApplyLive,
		Title:       "Previews: live previews per app",
		Description: "Most live previews one app may hold, from 0 to 1000; 0 means no cap. An app's own cap wins. When full, the oldest preview is replaced, or the new one is refused if the app's policy says reject. Applies to the next preview.",
	}, 0, previewCapCeiling)
	registerLimit(Definition{
		Key: KeyPreviewMaxTotal, Category: CategoryDeploys, Default: "50", Env: "APP_PREVIEW_ENV_MAX_TOTAL", Apply: ApplyLive,
		Title:       "Previews: live previews in total",
		Description: "Most live previews across all apps, from 0 to 1000; 0 means no cap. Applies to the next preview.",
	}, 0, previewCapCeiling)
	Register(Definition{
		Key: KeyPreviewSizeProfile, Category: CategoryDeploys, Kind: KindString, Default: PreviewSizeStandard, Env: "APP_PREVIEW_SIZE_PROFILE", Apply: ApplyLive,
		CheckValue:  oneOfCheck(PreviewSizeSmall, PreviewSizeStandard, PreviewSizeLarge, PreviewSizeXLarge),
		Title:       "Previews: size profile",
		Description: "Memory and CPU ceiling for preview containers: small (128Mi, 0.1 CPU), standard (256Mi, 0.25 CPU), large (512Mi, 0.5 CPU) or xlarge (1Gi, 1 CPU). An app's own limits win. Applies to the next preview deploy.",
	})
	Register(Definition{
		Key: KeyPreviewNoindex, Category: CategoryDeploys, Kind: KindBool, Default: "true", Apply: ApplyLive,
		Title:       "Hide previews from search engines",
		Description: "When on, every pull request preview and branch deploy of an app answers with X-Robots-Tag: noindex and a deny-all robots.txt. The parent app is not affected. On by default. Applies on the next routing pass.",
	})
}
