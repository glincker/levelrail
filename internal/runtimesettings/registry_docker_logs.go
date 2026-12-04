package runtimesettings

// Limits on the engine log reads the control plane makes itself. Follows are bounded by their consumer.
const (
	KeyDockerLogReadIdle     = "docker.log_read_idle_seconds"
	KeyDockerLogReadMax      = "docker.log_read_max_seconds"
	KeyDockerLogReaderMaxAge = "docker.log_reader_max_age_minutes"
)

func init() {
	// ref: 4de27906ea7c
	registerLimit(Definition{
		Key: KeyDockerLogReadIdle, Category: CategoryObservability, Default: "30", Env: "APP_DOCKER_LOG_READ_IDLE_SECONDS", Apply: ApplyLive,
		Title:       "Docker log read idle timeout",
		Description: "Seconds a one shot container log read may go without data from Docker before it is closed, from 1 to 600. A saved change applies to the next read.",
	}, 1, 600)
	registerLimit(Definition{
		Key: KeyDockerLogReadMax, Category: CategoryObservability, Default: "300", Env: "APP_DOCKER_LOG_READ_MAX_SECONDS", Apply: ApplyLive,
		Title:       "Docker log read time limit",
		Description: "Longest a one shot container log read may take in total before it is closed, from 5 to 3600 seconds. Live follows end when the reader goes away.",
	}, 5, 3600)
	registerLimit(Definition{
		Key: KeyDockerLogReaderMaxAge, Category: CategoryObservability, Default: "60", Env: "APP_DOCKER_LOG_READER_MAX_AGE_MINUTES", Apply: ApplyLive,
		Title:       "Long running log reader age",
		Description: "Minutes a docker logs process the control plane did not start may run before doctor and alerts report it, from 5 to 10080.",
	}, 5, 10080)
}
