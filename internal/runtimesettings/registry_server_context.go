package runtimesettings

// Caps for the server context pack an AI harness reads (GET /api/v1/server-context).
const (
	KeyServerContextMaxBytes = "server_context.max_bytes"
	KeyServerContextMaxItems = "server_context.max_items"
)

func init() {
	// ref: 95e5d3bf759c
	Register(Definition{
		Key: KeyServerContextMaxBytes, Category: CategorySecurity, Kind: KindInt, Default: "16384",
		Env: "APP_SERVER_CONTEXT_MAX_BYTES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(2048, 262144),
		Title:       "Server context size limit (bytes)",
		Description: "Largest server context summary returned to an AI harness. Lists are shortened to fit and the omitted counts are reported.",
	})
	Register(Definition{
		Key: KeyServerContextMaxItems, Category: CategorySecurity, Kind: KindInt, Default: "50",
		Env: "APP_SERVER_CONTEXT_MAX_ITEMS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 500),
		Title:       "Server context entries per section",
		Description: "Most apps, databases, domains and other entries listed in each section of the server context summary.",
	})
}
