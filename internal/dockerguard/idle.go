package dockerguard

import (
	"os"
	"time"
)

const (
	envIdleConnTimeout     = "APP_DOCKER_IDLE_CONN_TIMEOUT"
	defaultIdleConnTimeout = 10 * time.Second
)

// idleConnTimeout bounds how long an unused upstream socket, and its goroutines, stay open.
func idleConnTimeout() time.Duration {
	// ref: b7a901ba89e6
	if d, err := time.ParseDuration(os.Getenv(envIdleConnTimeout)); err == nil && d > 0 {
		return d
	}
	return defaultIdleConnTimeout
}
