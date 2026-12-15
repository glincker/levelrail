package runtimesettings

// Keys for the docker events feed served at /api/v1/system/docker/events.
const (
	KeyDockerEventsMaxPerSecond = "events.docker_max_per_second"
	KeyDockerEventsBuffer       = "events.docker_buffer"
)

func init() {
	// ref: 6ba7dd9f4d9b
	registerLimit(Definition{
		Key: KeyDockerEventsMaxPerSecond, Category: CategoryObservability, Default: "50", Env: "APP_DOCKER_EVENTS_MAX_PER_SECOND", Apply: ApplyLive,
		Title:       "Docker events: rate cap per stream",
		Description: "Most docker events one live stream sends each second, from 1 to 1000. Extra events in that second are dropped and counted. Applies to streams opened after the change.",
	}, 1, 1000)
	registerLimit(Definition{
		Key: KeyDockerEventsBuffer, Category: CategoryObservability, Default: "128", Env: "APP_DOCKER_EVENTS_BUFFER", Apply: ApplyLive,
		Title:       "Docker events: buffer per stream",
		Description: "Events queued for a slow reader before new ones are dropped and counted, from 8 to 4096. Applies to streams opened after the change.",
	}, 8, 4096)
}
