package runtimesettings

// KeyStatusResponseChart turns on the response time chart of the public status page.
const KeyStatusResponseChart = "status_page.response_chart"

func init() {
	// ref: aacfee967f58
	Register(Definition{
		Key: KeyStatusResponseChart, Category: CategoryObservability, Kind: KindBool, Default: "false", Env: "APP_STATUS_RESPONSE_CHART", Apply: ApplyLive,
		Title:       "Status page response time chart",
		Description: "Shows a response time chart for each app component on the public status page, from stored health probe results. Off by default; only the component display name is published.",
	})
}
