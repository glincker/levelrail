package build

import (
	"context"
	"testing"
	"time"
)

func TestRaisedLimitAdmitsQueuedBuildsWithoutARelease(t *testing.T) {
	l := NewLimiter(nil, fixed(Limits{}))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := l.acquire(ctx, "n", 1, ""); err != nil {
		t.Fatal(err)
	}
	queued := make(chan error, 1)
	go func() { queued <- l.acquire(ctx, "n", 1, "") }()
	waitForWaiters(t, l, 1)

	if err := l.acquire(ctx, "n", 3, ""); err != nil {
		t.Fatalf("new build stayed queued with free slots: %v", err)
	}
	if err := <-queued; err != nil {
		t.Fatalf("older build stayed queued with free slots: %v", err)
	}
}
