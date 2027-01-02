package runtimesettings

// KeyProxyChecksPerMinute limits outbound checks of a user supplied proxy address.
const KeyProxyChecksPerMinute = "proxy.checks_per_minute"

func init() {
	// ref: e796a4628c80
	registerLimit(Definition{
		Key: KeyProxyChecksPerMinute, Category: CategoryDeploys, Default: "10", Env: "APP_PROXY_CHECKS_PER_MINUTE", Apply: ApplyLive,
		Title:       "Proxy checks per minute",
		Description: "Most times per minute the server dials a proxy address to check that requests reach it, from 1 to 120. Over the limit the check answers 429. The next check uses a changed value.",
	}, 1, 120)
}
