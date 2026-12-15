package runtimesettings

// KeyOnboardingQuickstartSampleTemplate is the catalog template the quickstart offers as a one-click sample.
const KeyOnboardingQuickstartSampleTemplate = "onboarding.quickstart_sample_template"

func init() {
	// ref: 0e06cafc68af
	Register(Definition{
		Key: KeyOnboardingQuickstartSampleTemplate, Category: CategoryExperimental, Kind: KindString, Default: "mazanoke",
		Env: "APP_ONBOARDING_QUICKSTART_SAMPLE_TEMPLATE", Apply: ApplyLive,
		Title:       "Onboarding: quickstart sample template",
		Description: "Template id the empty-state quickstart offers as a one-click sample deploy. Empty hides the sample button. The next quickstart read uses a changed value.",
	})
}
