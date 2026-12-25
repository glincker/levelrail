package alerting

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

// StopObserver sees every lifecycle event of an app's containers, to measure how they stop.
type StopObserver interface {
	ObserveStop(ctx context.Context, app string, ev docker.Event)
}

// WithStops hands each app container event to o.
func (t *RestartTracker) WithStops(o StopObserver) *RestartTracker {
	// ref: 19ae92ea9481
	t.stops = o
	return t
}

func (t *RestartTracker) observeStop(ctx context.Context, resourceID string, ev docker.Event) {
	if app, ok := strings.CutPrefix(resourceID, "service:"); ok && t.stops != nil {
		t.stops.ObserveStop(ctx, app, ev)
	}
}
