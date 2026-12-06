package failure

// retryableCodes are the only failure classes a deploy retries on: transient
// network and rate limit problems. A build, test, health check or config
// failure never appears here, whatever its retryable flag says.
var retryableCodes = map[string]bool{
	CodeRegistryRateLimited: true,
	CodeGitHostUnreachable:  true,
	CodeRegistryPushFailed:  true,
	CodeDockerUnreachable:   true,
}

// AutoRetryAllowed reports whether a deploy that failed with code may be retried automatically.
func AutoRetryAllowed(code string) bool { return retryableCodes[code] }

// ref: ca90ca2612cc
