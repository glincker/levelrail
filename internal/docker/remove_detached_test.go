package docker

import (
	"context"
	"errors"
	"testing"
)

type hungRemover struct{}

func (hungRemover) Remove(ctx context.Context, _ string, _ bool) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestRemoveDetachedTimesOutAfterParentCancel(t *testing.T) {
	t.Setenv(helperRemoveTimeoutEnv, "1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Canceled would mean the parent leaked through; only the own deadline is right.
	if err := RemoveDetached(ctx, hungRemover{}, "helper"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}
