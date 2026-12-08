package runtimesettings

// KeySystemDiagnosticsBundleMaxMB caps the uncompressed size of the support zip the control plane builds.
const KeySystemDiagnosticsBundleMaxMB = "system.diagnostics_bundle_max_mb"

func init() {
	// ref: d2af2ea9b1bd
	registerLimit(Definition{
		Key: KeySystemDiagnosticsBundleMaxMB, Category: CategoryObservability, Default: "50", Env: "APP_SYSTEM_DIAGNOSTICS_BUNDLE_MAX_MB", Apply: ApplyLive,
		Title:       "Diagnostics bundle size limit",
		Description: "Largest support zip, in megabytes before compression, the control plane builds for Download diagnostics. From 1 to 1024. The next download uses a changed value.",
	}, 1, 1024)
}
