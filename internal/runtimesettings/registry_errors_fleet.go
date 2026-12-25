package runtimesettings

// Keys for the error inbox across apps and its shared causes.
const (
	KeyErrorsFleetListLimit          = "errors.fleet_list_limit"
	KeyErrorsFleetScanLimit          = "errors.fleet_scan_limit"
	KeyErrorsFleetStatusMaxItems     = "errors.fleet_status_max_items"
	KeyErrorsFleetWindowHours        = "errors.fleet_window_hours"
	KeyErrorsCauseWindowMinutes      = "errors.cause_window_minutes"
	KeyErrorsCauseDeployAfterMinutes = "errors.cause_deploy_window_minutes"
	KeyErrorsCauseDeployHistory      = "errors.cause_deploy_history"
	KeyErrorsCauseCacheSeconds       = "errors.cause_cache_seconds"
	KeyErrorsCauseAttentionSeconds   = "errors.cause_attention_cache_seconds"
)

func init() {
	// ref: 1757927c9fca
	registerLimit(Definition{
		Key: KeyErrorsFleetListLimit, Category: CategoryObservability, Default: "200", Env: "APP_ERROR_FLEET_LIST_LIMIT", Apply: ApplyLive,
		Title:       "Error inbox: errors listed",
		Description: "Most errors of all apps returned in one list. From 1 to 2000.",
	}, 1, 2000)
	registerLimit(Definition{
		Key: KeyErrorsFleetScanLimit, Category: CategoryObservability, Default: "1000", Env: "APP_ERROR_FLEET_SCAN_LIMIT", Apply: ApplyLive,
		Title:       "Error inbox: errors grouped",
		Description: "Most open errors, newest first, read to find shared causes. From 10 to 5000.",
	}, 10, 5000)
	registerLimit(Definition{
		Key: KeyErrorsFleetStatusMaxItems, Category: CategoryObservability, Default: "500", Env: "APP_ERROR_FLEET_STATUS_MAX_ITEMS", Apply: ApplyLive,
		Title:       "Error inbox: errors changed at once",
		Description: "Most errors one resolve or ignore request may change. From 1 to 2000.",
	}, 1, 2000)
	registerLimit(Definition{
		Key: KeyErrorsFleetWindowHours, Category: CategoryObservability, Default: "24", Env: "APP_ERROR_FLEET_WINDOW_HOURS", Apply: ApplyLive,
		Title:       "Error inbox: time window",
		Description: "Hours of errors shown and grouped when no time is asked for. From 1 to 720.",
	}, 1, 720)
	registerLimit(Definition{
		Key: KeyErrorsCauseWindowMinutes, Category: CategoryObservability, Default: "10", Env: "APP_ERROR_CAUSE_WINDOW_MINUTES", Apply: ApplyLive,
		Title:       "Error causes: outage window",
		Description: "Errors naming the same database or app count as one outage when they first appear within this many minutes. From 1 to 1440.",
	}, 1, 1440)
	registerLimit(Definition{
		Key: KeyErrorsCauseDeployAfterMinutes, Category: CategoryObservability, Default: "30", Env: "APP_ERROR_CAUSE_DEPLOY_WINDOW_MINUTES", Apply: ApplyLive,
		Title:       "Error causes: after a deploy",
		Description: "An error first seen within this many minutes after a deploy went live is attributed to it. From 1 to 1440.",
	}, 1, 1440)
	registerLimit(Definition{
		Key: KeyErrorsCauseDeployHistory, Category: CategoryObservability, Default: "50", Env: "APP_ERROR_CAUSE_DEPLOY_HISTORY", Apply: ApplyLive,
		Title:       "Error causes: deploys read",
		Description: "Newest deploys of an app read to match its errors. From 2 to 500.",
	}, 2, 500)
	registerLimit(Definition{
		Key: KeyErrorsCauseCacheSeconds, Category: CategoryObservability, Default: "30", Env: "APP_ERROR_CAUSE_CACHE_SECONDS", Apply: ApplyLive,
		Title:       "Error causes: page cache",
		Description: "Seconds grouped causes are reused on the Errors page and CLI for the same access and filters. From 1 to 600.",
	}, 1, 600)
	registerLimit(Definition{
		Key: KeyErrorsCauseAttentionSeconds, Category: CategoryObservability, Default: "300", Env: "APP_ERROR_CAUSE_ATTENTION_CACHE_SECONDS", Apply: ApplyLive,
		Title:       "Error causes: inbox cache",
		Description: "Seconds the inbox reuses grouped causes before reading errors again. From 10 to 3600.",
	}, 10, 3600)
}
