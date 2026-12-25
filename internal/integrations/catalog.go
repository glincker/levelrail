// Package integrations holds the curated catalog of third-party tools
// an app can attach (internal/catalog's deployable-template catalog is
// unrelated: this is per-app add-ons, not services to deploy). An entry
// only injects env vars; internal/tracking fills the ones it can fetch.
package integrations

// Field types are descriptive only, driving which input affordance the
// UI shows for a catalog entry's env var; nothing here validates a
// value against its type.
const (
	FieldTypeAPIKey    = "api_key"
	FieldTypeDSN       = "dsn"
	FieldTypeToken     = "token"
	FieldTypeProjectID = "project_id"
	FieldTypeSite      = "site"
	FieldTypeHost      = "host"
)

// EnvVar is one environment variable a catalog Integration injects into
// an attached app's container. Name is the exact variable name the
// vendor's own SDK reads, verified against that vendor's current docs
// (DocsURL on the owning Integration), never guessed.
type EnvVar struct {
	Name     string
	Type     string
	Required bool
	// Default is injected when Required is false and no value was
	// supplied at attach time, e.g. PostHog's host defaulting to its US
	// cloud region.
	Default     string
	Placeholder string
}

// Integration is one curated tool an app can attach.
type Integration struct {
	Key         string
	Name        string
	Description string
	DocsURL     string
	EnvVars     []EnvVar
	// Frameworks names the frameworks this integration is most relevant
	// for, matching internal/build's detected framework identifiers once
	// that detection work lands (framework-native deploys design, item 2). Empty means
	// relevant regardless of framework: this catalog must degrade
	// gracefully with no framework detected at all, not depend on it.
	Frameworks []string
}

// Catalog is every integration an app can attach, source of GET
// /api/v1/integrations. Env var names below are verified against each
// vendor's own current setup docs (DocsURL), not guessed.
var Catalog = []Integration{
	{
		Key:         "sentry",
		Name:        "Sentry",
		Description: "Error tracking and performance monitoring. Self-hosted/OSS Sentry instances work too, point the DSN at your own instance.",
		DocsURL:     "https://docs.sentry.io/platforms/node/configuration/options/",
		EnvVars: []EnvVar{
			{Name: "SENTRY_DSN", Type: FieldTypeDSN, Required: true, Placeholder: "https://<key>@o0.ingest.sentry.io/0"},
		},
	},
	{
		Key:         "posthog",
		Name:        "PostHog",
		Description: "Product analytics, feature flags, and session replay. Self-hosted/OSS PostHog works too, set the host below.",
		DocsURL:     "https://posthog.com/docs/libraries/next-js",
		EnvVars: []EnvVar{
			{Name: "NEXT_PUBLIC_POSTHOG_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "phc_..."},
			{Name: "NEXT_PUBLIC_POSTHOG_HOST", Type: FieldTypeHost, Required: false, Default: "https://us.i.posthog.com", Placeholder: "https://us.i.posthog.com"},
		},
		Frameworks: []string{"nextjs"},
	},
	{
		Key:         "glitchtip",
		Name:        "GlitchTip",
		Description: "Free, self-hosted, open-source error tracking. Sentry-SDK-compatible: reads the same SENTRY_DSN, existing Sentry SDKs work unchanged.",
		DocsURL:     "https://glitchtip.com/sdkdocs/node",
		EnvVars: []EnvVar{
			{Name: "SENTRY_DSN", Type: FieldTypeDSN, Required: true, Placeholder: "https://<key>@glitchtip.example.com/0"},
		},
	},
	{
		Key:         "oneuptime",
		Name:        "OneUptime",
		Description: "Open-source, self-hostable error tracking, uptime monitoring, incidents, logs, and APM over OpenTelemetry.",
		DocsURL:     "https://oneuptime.com/docs/en/telemetry/open-telemetry",
		EnvVars: []EnvVar{
			{Name: "OTEL_EXPORTER_OTLP_ENDPOINT", Type: FieldTypeHost, Required: false, Default: "https://oneuptime.com/otlp", Placeholder: "https://oneuptime.example.com/otlp"},
			{Name: "OTEL_EXPORTER_OTLP_HEADERS", Type: FieldTypeToken, Required: true, Placeholder: "x-oneuptime-token=<service-token>"},
			{Name: "OTEL_SERVICE_NAME", Type: FieldTypeProjectID, Required: false, Placeholder: "my-service"},
		},
	},
	{
		Key:         "plausible",
		Name:        "Plausible",
		Description: "Privacy-first, self-hostable web analytics. Lighter-weight alternative to PostHog for pageview and visitor stats only.",
		DocsURL:     "https://plausible.io/docs/nextjs-integration",
		EnvVars: []EnvVar{
			{Name: "NEXT_PUBLIC_PLAUSIBLE_DOMAIN", Type: FieldTypeSite, Required: true, Placeholder: "app.example.com"},
			{Name: "NEXT_PUBLIC_PLAUSIBLE_API_HOST", Type: FieldTypeHost, Required: false, Default: "https://plausible.io", Placeholder: "https://plausible.example.com"},
		},
		Frameworks: []string{"nextjs"},
	},
	{
		Key:         "datadog",
		Name:        "Datadog",
		Description: "APM tracing, infrastructure, and log monitoring.",
		DocsURL:     "https://docs.datadoghq.com/tracing/trace_collection/library_config/nodejs/",
		EnvVars: []EnvVar{
			{Name: "DD_API_KEY", Type: FieldTypeAPIKey, Required: true},
			{Name: "DD_SITE", Type: FieldTypeSite, Required: false, Default: "datadoghq.com", Placeholder: "datadoghq.com"},
		},
	},
	{
		Key:         "axiom",
		Name:        "Axiom",
		Description: "Log and event data platform.",
		DocsURL:     "https://axiom.co/docs/send-data/nextjs",
		EnvVars: []EnvVar{
			{Name: "AXIOM_TOKEN", Type: FieldTypeToken, Required: true},
			{Name: "AXIOM_DATASET", Type: FieldTypeProjectID, Required: true, Placeholder: "my-dataset"},
		},
		Frameworks: []string{"nextjs"},
	},
	{
		Key:         "betterstack",
		Name:        "Better Stack",
		Description: "Log management and uptime monitoring.",
		DocsURL:     "https://betterstack.com/docs/logs/javascript/install/",
		EnvVars: []EnvVar{
			{Name: "LOGTAIL_SOURCE_TOKEN", Type: FieldTypeToken, Required: true},
		},
	},
	{
		Key:         "logsnag",
		Name:        "LogSnag",
		Description: "Real-time event notifications and analytics.",
		DocsURL:     "https://docs.logsnag.com/quick-start",
		EnvVars: []EnvVar{
			{Name: "LOGSNAG_TOKEN", Type: FieldTypeToken, Required: true},
			{Name: "LOGSNAG_PROJECT", Type: FieldTypeProjectID, Required: true, Placeholder: "my-project"},
		},
	},
	{
		Key:         "bugsnag",
		Name:        "BugSnag",
		Description: "Error monitoring and stability management.",
		DocsURL:     "https://docs.bugsnag.com/platforms/javascript/",
		EnvVars: []EnvVar{
			{Name: "BUGSNAG_API_KEY", Type: FieldTypeAPIKey, Required: true},
		},
	},
	{
		Key:         "newrelic",
		Name:        "New Relic",
		Description: "Full-stack observability and APM.",
		DocsURL:     "https://docs.newrelic.com/docs/apm/agents/nodejs-agent/installation-configuration/install-nodejs-agent/",
		EnvVars: []EnvVar{
			{Name: "NEW_RELIC_LICENSE_KEY", Type: FieldTypeAPIKey, Required: true},
		},
	},
	{
		Key:         "openai",
		Name:        "OpenAI",
		Description: "Language, image and audio models over an API.",
		DocsURL:     "https://platform.openai.com/docs/quickstart",
		EnvVars: []EnvVar{
			{Name: "OPENAI_API_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "sk-..."},
			{Name: "OPENAI_BASE_URL", Type: FieldTypeHost, Required: false, Placeholder: "https://api.openai.com/v1"},
		},
	},
	{
		Key:         "anthropic",
		Name:        "Anthropic",
		Description: "Claude language models over an API.",
		DocsURL:     "https://docs.anthropic.com/en/api/client-sdks",
		EnvVars: []EnvVar{
			{Name: "ANTHROPIC_API_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "sk-ant-..."},
			{Name: "ANTHROPIC_BASE_URL", Type: FieldTypeHost, Required: false, Placeholder: "https://api.anthropic.com"},
		},
	},
	{
		Key:         "openrouter",
		Name:        "OpenRouter",
		Description: "One API key for language models from many vendors.",
		DocsURL:     "https://openrouter.ai/docs/quickstart",
		EnvVars: []EnvVar{
			{Name: "OPENROUTER_API_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "sk-or-..."},
		},
	},
	{
		Key:         "stripe",
		Name:        "Stripe",
		Description: "Payments and subscriptions.",
		DocsURL:     "https://docs.stripe.com/keys",
		EnvVars: []EnvVar{
			{Name: "STRIPE_SECRET_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "sk_live_..."},
			{Name: "STRIPE_WEBHOOK_SECRET", Type: FieldTypeToken, Required: false, Placeholder: "whsec_..."},
		},
	},
	{
		Key:         "resend",
		Name:        "Resend",
		Description: "Transactional email over an API.",
		DocsURL:     "https://resend.com/docs/send-with-nodejs",
		EnvVars: []EnvVar{
			{Name: "RESEND_API_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "re_..."},
		},
	},
	{
		Key:         "clerk",
		Name:        "Clerk",
		Description: "Sign-in, user profiles and organizations.",
		DocsURL:     "https://clerk.com/docs/guides/development/clerk-environment-variables",
		EnvVars: []EnvVar{
			{Name: "NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY", Type: FieldTypeProjectID, Required: true, Placeholder: "pk_live_..."},
			{Name: "CLERK_SECRET_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "sk_live_..."},
		},
		Frameworks: []string{"nextjs"},
	},
	{
		Key:         "upstash",
		Name:        "Upstash Redis",
		Description: "Serverless Redis over HTTP.",
		DocsURL:     "https://upstash.com/docs/redis/sdks/ts/getstarted",
		EnvVars: []EnvVar{
			{Name: "UPSTASH_REDIS_REST_URL", Type: FieldTypeHost, Required: true, Placeholder: "https://example.upstash.io"},
			{Name: "UPSTASH_REDIS_REST_TOKEN", Type: FieldTypeToken, Required: true},
		},
	},
	{
		Key:         "cloudinary",
		Name:        "Cloudinary",
		Description: "Image and video storage, resizing and delivery.",
		DocsURL:     "https://cloudinary.com/documentation/node_integration",
		EnvVars: []EnvVar{
			{Name: "CLOUDINARY_URL", Type: FieldTypeToken, Required: true, Placeholder: "cloudinary://<key>:<secret>@<cloud>"},
		},
	},
	{
		Key:         "langfuse",
		Name:        "Langfuse",
		Description: "Open-source tracing and evaluation for language model apps. Self-hosted servers work too, set the address below.",
		DocsURL:     "https://langfuse.com/docs/observability/sdk/overview",
		EnvVars: []EnvVar{
			{Name: "LANGFUSE_PUBLIC_KEY", Type: FieldTypeProjectID, Required: true, Placeholder: "pk-lf-..."},
			{Name: "LANGFUSE_SECRET_KEY", Type: FieldTypeAPIKey, Required: true, Placeholder: "sk-lf-..."},
			{Name: "LANGFUSE_BASE_URL", Type: FieldTypeHost, Required: false, Default: "https://cloud.langfuse.com", Placeholder: "https://langfuse.example.com"},
		},
	},
	{
		Key:         "unleash",
		Name:        "Unleash",
		Description: "Open-source, self-hostable feature flags.",
		DocsURL:     "https://docs.getunleash.io/sdks/next-js",
		EnvVars: []EnvVar{
			{Name: "UNLEASH_SERVER_API_URL", Type: FieldTypeHost, Required: true, Placeholder: "https://unleash.example.com/api"},
			{Name: "UNLEASH_SERVER_API_TOKEN", Type: FieldTypeToken, Required: true},
		},
		Frameworks: []string{"nextjs"},
	},
}

// Get returns the catalog entry for key, or ok=false if key doesn't
// match any entry (e.g. removed from the catalog after an app already
// attached it).
func Get(key string) (Integration, bool) {
	for _, i := range Catalog {
		if i.Key == key {
			return i, true
		}
	}
	return Integration{}, false
}
