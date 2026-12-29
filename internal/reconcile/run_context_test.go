package reconcile

import (
	"context"
	"errors"
	"testing"
	"time"
)

func waitDone(ctx context.Context, t *testing.T) {
	t.Helper()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("context never ended")
	}
}

func TestRunContext(t *testing.T) {
	t.Run("times out like WithTimeout", func(t *testing.T) {
		ctx, cancel := NewRunContext(context.Background(), 10*time.Millisecond)
		defer cancel()
		child, stop := context.WithTimeout(ctx, time.Hour)
		defer stop()
		waitDone(child, t)
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) || !errors.Is(child.Err(), context.DeadlineExceeded) {
			t.Fatalf("err = %v, child = %v, want deadline exceeded", ctx.Err(), child.Err())
		}
	})
	t.Run("extension outlives the first deadline at every level", func(t *testing.T) {
		outer, cancel := NewRunContext(context.Background(), 50*time.Millisecond)
		defer cancel()
		inner, stop := NewRunContext(context.WithoutCancel(outer), 50*time.Millisecond)
		defer stop()
		ExtendRun(inner, time.Hour)
		time.Sleep(120 * time.Millisecond)
		if outer.Err() != nil || inner.Err() != nil {
			t.Fatalf("outer = %v, inner = %v, want both still open", outer.Err(), inner.Err())
		}
	})
	t.Run("an extended run still ends with its parent", func(t *testing.T) {
		parent, end := context.WithCancel(context.Background())
		ctx, cancel := NewRunContext(parent, time.Minute)
		defer cancel()
		ExtendRun(ctx, time.Hour)
		end()
		waitDone(ctx, t)
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("err = %v, want canceled", ctx.Err())
		}
	})
}
