package runtimesettings

// Registered keys for check only proxy configuration repositories.
const (
	KeyProxyRepoIntervalSecs    = "proxy.repo_interval_seconds"
	KeyProxyRepoMinCheckGapSecs = "proxy.repo_min_check_gap_seconds"
	KeyProxyRepoMaxParallel     = "proxy.repo_max_parallel_checks"
	KeyProxyRepoMaxBackoffSecs  = "proxy.repo_max_backoff_seconds"
	KeyProxyRepoMaxFiles        = "proxy.repo_max_files"
	KeyProxyRepoMaxKB           = "proxy.repo_max_kb"
	KeyProxyReleasesKeep        = "proxy.releases_keep"
	KeyProxyRepoDeliveryDays    = "proxy.repo_delivery_memory_days"
	KeyProxyCheckTimeoutSecs    = "proxy.check_timeout_seconds"
	KeyProxyCheckMemoryMB       = "proxy.check_memory_mb"
	KeyProxyCheckCPUMillis      = "proxy.check_cpu_millis"
	KeyProxyCheckImageNginx     = "proxy.check_image_nginx"
	KeyProxyCheckImageHAProxy   = "proxy.check_image_haproxy"

	KeyProxyCertRetryCooldownSecs = "proxy.cert_retry_cooldown_seconds"
)

func init() {
	// ref: 318b64ca446c
	num := func(key, def, env string, lo, hi int, title, desc string) {
		Register(Definition{
			Key: key, Category: CategoryDeploys, Kind: KindInt, Default: def, Env: env, Apply: ApplyLive,
			CheckValue: intRangeCheck(lo, hi), Title: title, Description: desc,
		})
	}
	image := func(key, def, env, title, desc string) {
		Register(Definition{
			Key: key, Category: CategoryDeploys, Kind: KindString, Default: def, Env: env, Apply: ApplyLive,
			Title: title, Description: desc,
		})
	}
	num(KeyProxyRepoIntervalSecs, "300", "APP_PROXY_REPO_INTERVAL", 60, 86400, "Proxy repository check interval",
		"Seconds between two automatic checks of a proxy configuration repository, from 60 to 86400. The next tick uses a changed value.")
	num(KeyProxyRepoMinCheckGapSecs, "10", "APP_PROXY_REPO_MIN_CHECK_GAP_SECONDS", 1, 3600, "Proxy repository check cooldown",
		"Shortest gap in seconds between two manual or webhook checks of one proxy repository, from 1 to 3600. The next check uses a changed value.")
	num(KeyProxyRepoMaxParallel, "2", "APP_PROXY_REPO_MAX_PARALLEL_CHECKS", 1, 16, "Proxy repository parallel checks",
		"Most proxy repository checks running at once, from 1 to 16. The next check uses a changed value.")
	num(KeyProxyRepoMaxBackoffSecs, "3600", "APP_PROXY_REPO_MAX_BACKOFF_SECONDS", 60, 86400, "Proxy repository retry wait",
		"Longest wait in seconds between automatic checks of a proxy repository that cannot be fetched, from 60 to 86400. The wait doubles after each failure and is never shorter than the check interval. The next check uses a changed value.")
	num(KeyProxyRepoMaxFiles, "200", "APP_PROXY_REPO_MAX_FILES", 1, 2000, "Proxy repository file cap",
		"Most files read under the path of a proxy repository, from 1 to 2000. The next check uses a changed value.")
	num(KeyProxyRepoMaxKB, "2048", "APP_PROXY_REPO_MAX_KB", 1, 16384, "Proxy repository size cap",
		"Largest total size in KB of the files read under the path of a proxy repository, from 1 to 16384. The next check uses a changed value.")
	num(KeyProxyReleasesKeep, "50", "APP_PROXY_RELEASES_KEEP", 1, 1000, "Proxy release history size",
		"Releases kept per proxy repository, from 1 to 1000. The next check uses a changed value.")
	num(KeyProxyRepoDeliveryDays, "7", "APP_PROXY_REPO_DELIVERY_MEMORY_DAYS", 1, 90, "Proxy webhook replay memory",
		"Days a proxy repository webhook delivery is remembered so a replay is ignored, from 1 to 90. The next delivery uses a changed value.")
	num(KeyProxyCheckTimeoutSecs, "60", "APP_PROXY_CHECK_TIMEOUT_SECONDS", 5, 600, "Proxy config check timeout",
		"Seconds one configuration check may run in its container, from 5 to 600. The next check uses a changed value.")
	num(KeyProxyCheckMemoryMB, "256", "APP_PROXY_CHECK_MEMORY_MB", 64, 4096, "Proxy config check memory",
		"Memory limit in MB of the checker container, from 64 to 4096. The next check uses a changed value.")
	num(KeyProxyCheckCPUMillis, "1000", "APP_PROXY_CHECK_CPU_MILLIS", 100, 8000, "Proxy config check CPU",
		"CPU limit of the checker container in thousandths of a core, from 100 to 8000. The next check uses a changed value.")
	num(KeyProxyCertRetryCooldownSecs, "300", "APP_PROXY_CERT_RETRY_COOLDOWN_SECONDS", 10, 86400, "Proxy certificate retry cooldown",
		"Shortest gap in seconds between two certificate retries of one domain through the managed proxy, from 10 to 86400. The next retry uses a changed value.")
	image(KeyProxyCheckImageNginx, "nginx:1.27-alpine", "APP_PROXY_CHECK_IMAGE_NGINX", "Nginx checker image",
		"Image that runs nginx -t on a configuration repository. Use the tag or digest of the nginx that serves the configuration. The next check uses a changed value.")
	image(KeyProxyCheckImageHAProxy, "haproxy:3.0-alpine", "APP_PROXY_CHECK_IMAGE_HAPROXY", "HAProxy checker image",
		"Image that runs haproxy -c on a configuration repository. Use the tag or digest of the HAProxy that serves the configuration. The next check uses a changed value.")
}
