package telemetry

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunSkipsTargetListingWhenNothingIsDue(t *testing.T) {
	p := NewPresence(time.Minute)
	c := NewCollector(nil, nil, 5*time.Millisecond, nil)
	c.SetPresence(p, time.Hour)
	var calls atomic.Int32
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	// A listing error keeps the test off the store.
	_ = c.Run(ctx, func(context.Context) ([]Target, error) {
		calls.Add(1)
		return nil, context.Canceled
	})
	if got := calls.Load(); got != 1 {
		t.Fatalf("listings = %d, want 1 (the first due tick only)", got)
	}
}
