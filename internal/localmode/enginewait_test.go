package localmode

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestEngineWait(t *testing.T) {
	w := EngineWait{Limit: time.Second, MaxPause: time.Millisecond, firstPause: time.Millisecond}
	down := errors.New("down")
	tries := 0
	if err := w.Wait(context.Background(), func(context.Context) error {
		if tries++; tries < 3 {
			return down
		}
		return nil
	}); err != nil || tries != 3 {
		t.Fatalf("back: %v after %d", err, tries)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.Wait(ctx, func(context.Context) error { return down }); !errors.Is(err, context.Canceled) {
		t.Fatalf("stop while waiting: %v", err)
	}
	w.Limit = 0
	if err := w.Wait(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, ErrEngineGone) {
		t.Fatalf("waiting off: %v", err)
	}
}
