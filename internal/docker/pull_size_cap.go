package docker

import (
	"errors"
	"sync/atomic"
)

// ErrPullTooLarge is the cancel cause when a pull passes the live images.max_pull_mb cap.
var ErrPullTooLarge = errors.New("docker: image is larger than the allowed pull size")

var pullCapBytes atomic.Int64

// SetPullSizeCapMB applies the live images.max_pull_mb value; 0 or less turns the cap off.
func SetPullSizeCapMB(mb int) { pullCapBytes.Store(int64(mb) << 20) }

// capPullEvents wraps onPull so a pull whose known layer total passes the cap is cancelled early.
// It returns onPull unchanged when no cap is set.
func capPullEvents(onPull func(PullEvent), cancel func(error)) func(PullEvent) {
	// ref: 418f413f894c
	limit := pullCapBytes.Load()
	if limit <= 0 {
		return onPull
	}
	return func(ev PullEvent) {
		if ev.BytesTotal > limit {
			cancel(ErrPullTooLarge)
		}
		if onPull != nil {
			onPull(ev)
		}
	}
}
