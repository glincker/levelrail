package alerting

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const defaultNotifyRetryAfterMax = 15 * time.Second

var notifyRetryAfterMaxSource atomic.Pointer[func() time.Duration]

// SetNotifyRetryAfterMaxSource sets the longest Retry-After wait a send honors.
func SetNotifyRetryAfterMaxSource(fn func() time.Duration) { notifyRetryAfterMaxSource.Store(&fn) }

func notifyRetryAfterMax() time.Duration {
	// ref: d91bce8115b1
	if fn := notifyRetryAfterMaxSource.Load(); fn != nil {
		return (*fn)()
	}
	return defaultNotifyRetryAfterMax
}

// notifyRetryDelay is the wait before retrying err; ok is false when the receiver asks for more than the cap.
func notifyRetryDelay(err error, backoff time.Duration) (time.Duration, bool) {
	var httpErr *notifyHTTPError
	if !errors.As(err, &httpErr) || httpErr.statusCode != http.StatusTooManyRequests || httpErr.retryAfter <= 0 {
		return backoff, true
	}
	return httpErr.retryAfter, httpErr.retryAfter <= notifyRetryAfterMax()
}

// parseRetryAfter reads Retry-After as seconds or an HTTP date; 0 when absent, malformed or past.
func parseRetryAfter(h http.Header) time.Duration {
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if secs, err := strconv.ParseFloat(raw, 64); err == nil {
		if !(secs > 0) {
			return 0
		}
		// Clamped so a huge value cannot overflow into a negative duration.
		return time.Duration(min(secs, float64(24*60*60)) * float64(time.Second))
	}
	if t, err := http.ParseTime(raw); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}
