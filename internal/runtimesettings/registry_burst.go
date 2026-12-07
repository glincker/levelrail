package runtimesettings

// Keys that bound control plane bursts: inbound webhook concurrency and a fixed soft memory limit.
const (
	KeyAPIWebhookMaxConcurrent = "api.webhook_max_concurrent"
	KeyAPIWebhookQueueWaitMS   = "api.webhook_queue_wait_ms"
	KeyAPIWebhookMaxPerIP      = "api.webhook_max_per_ip"
	KeyAPIWebhookReadTimeoutMS = "api.webhook_read_timeout_ms"
	KeyFootprintMemLimitMB     = "footprint.memlimit_mb"
)

func init() {
	// ref: 1c86880c19fc
	registerLimit(Definition{
		Key: KeyAPIWebhookMaxConcurrent, Category: CategoryNetworking, Default: "32", Env: "APP_API_WEBHOOK_MAX_CONCURRENT", Apply: ApplyLive,
		Title:       "Inbound webhooks handled at once",
		Description: "Most inbound git, registry, pipeline and chat webhooks the API handles at the same time, from 1 to 4096. Extra deliveries wait in a short queue, then get HTTP 429 with a Retry-After header, so a storm cannot exhaust memory. A change applies to the next delivery.",
	}, 1, 4096)
	registerLimit(Definition{
		Key: KeyAPIWebhookQueueWaitMS, Category: CategoryNetworking, Default: "2000", Env: "APP_API_WEBHOOK_QUEUE_WAIT_MS", Apply: ApplyLive,
		Title:       "Inbound webhook queue wait",
		Description: "Milliseconds a webhook delivery waits for a free slot before it gets HTTP 429, from 0 to 60000. 0 answers 429 at once when every slot is busy. A change applies to the next delivery.",
	}, 0, 60000)
	registerLimit(Definition{
		Key: KeyAPIWebhookMaxPerIP, Category: CategoryNetworking, Default: "0", Env: "APP_API_WEBHOOK_MAX_PER_IP", Apply: ApplyLive,
		Title:       "Inbound webhooks per sender address",
		Description: "Most inbound webhook deliveries one client address may have in flight at once, from 0 to 4096. 0 uses a quarter of the concurrent webhook limit (at least 1), so one slow sender cannot hold every slot. A change applies to the next delivery.",
	}, 0, 4096)
	registerLimit(Definition{
		Key: KeyAPIWebhookReadTimeoutMS, Category: CategoryNetworking, Default: "10000", Env: "APP_API_WEBHOOK_READ_TIMEOUT_MS", Apply: ApplyLive,
		Title:       "Inbound webhook body read timeout",
		Description: "Milliseconds a webhook delivery has to send its whole body once it holds a slot, from 0 to 300000. 0 keeps the server's general read timeout. A change applies to the next delivery.",
	}, 0, 300000)
	registerLimit(Definition{
		Key: KeyFootprintMemLimitMB, Category: CategoryObservability, Default: "0", Env: "APP_GOMEMLIMIT_MB", Apply: ApplyLive,
		Title:       "Soft memory limit (MiB)",
		Description: "Fixed soft memory limit in MiB for the control plane process, from 0 to 1048576. 0 uses the percent setting instead. Set it on hosts where the container or host memory cannot be read. A value under 128 is treated as 0. Re-read every 30 seconds. Ignored while the GOMEMLIMIT environment variable is set.",
	}, 0, 1<<20)
}
