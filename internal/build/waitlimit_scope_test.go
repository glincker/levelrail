package build

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type pausedFor time.Duration

func (p pausedFor) Hold(ctx context.Context, wait func(string)) error {
	wait("waiting: the build queue is paused")
	select {
	case <-time.After(time.Duration(p)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type okBuilder struct{ Builder }

func (okBuilder) Build(context.Context, Request, func(ProgressEvent)) (*Result, error) {
	return &Result{}, nil
}

func TestPausedQueueAndSlotWaitOutliveMaxWait(t *testing.T) {
	SetMaxWaitResolver(func(context.Context) time.Duration { return 20 * time.Millisecond })
	SetQueueGate(pausedFor(100 * time.Millisecond))
	t.Cleanup(func() { SetQueueGate(nil); SetMaxWaitResolver(nil) })
	l := NewLimiter(okBuilder{}, func(context.Context, string) Limits { return Limits{MaxConcurrent: 1, Timeout: time.Second} })
	if _, err := l.Build(context.Background(), Request{Tag: "web:a"}, nil); err != nil {
		t.Fatalf("paused queue counted against the wait limit: %v", err)
	}
	SetQueueGate(nil)
	if err := l.acquire(context.Background(), "", 1, ""); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, func() { l.release("", "") })
	if _, err := l.Build(context.Background(), Request{Tag: "web:b"}, nil); err != nil {
		t.Fatalf("slot wait shorter than the build timeout failed: %v", err)
	}
}

func TestSlotWaitStaysBoundedAndSaysWhy(t *testing.T) {
	SetMaxWaitResolver(func(context.Context) time.Duration { return 10 * time.Millisecond })
	t.Cleanup(func() { SetMaxWaitResolver(nil) })
	l := NewLimiter(okBuilder{}, func(context.Context, string) Limits { return Limits{MaxConcurrent: 1, Timeout: 20 * time.Millisecond} })
	if err := l.acquire(context.Background(), "", 1, ""); err != nil {
		t.Fatal(err)
	}
	_, err := l.Build(context.Background(), Request{Tag: "web:c"}, nil)
	if !errors.Is(err, ErrWaitTimeout) || !strings.Contains(err.Error(), "twice the build timeout") {
		t.Fatalf("err = %v", err)
	}
}
