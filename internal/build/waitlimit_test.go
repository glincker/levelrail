package build

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type stuckGate struct{}

func (stuckGate) Admit(ctx context.Context, wait func(string)) error {
	wait("waiting: host under memory pressure")
	<-ctx.Done()
	return ctx.Err()
}

func (stuckGate) BuildCap(n int) int { return n }

func TestPressureWaitIsBoundedAndCountsAsWaiting(t *testing.T) {
	SetHostGate(stuckGate{})
	SetMaxWaitResolver(func(context.Context) time.Duration { return 300 * time.Millisecond })
	t.Cleanup(func() { SetHostGate(nil); SetMaxWaitResolver(nil) })
	l := NewLimiter(nil, func(context.Context, string) Limits { return Limits{MaxConcurrent: 2, Timeout: time.Minute} })

	done := make(chan error, 1)
	go func() {
		_, err := l.Build(context.Background(), Request{Tag: "web:abc"}, nil)
		done <- err
	}()
	deadline := time.After(250 * time.Millisecond)
	for {
		if load := l.Load(); len(load) == 1 && load[0].Waiting == 1 && load[0].Running == 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("held build not counted as waiting: %+v", l.Load())
		case <-time.After(time.Millisecond):
		}
	}
	if a := l.Active(); len(a) != 1 || !strings.Contains(a[0].WaitReason, "memory pressure") {
		t.Fatalf("Active() = %+v", a)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrWaitTimeout) || !strings.Contains(err.Error(), "build.max_wait_seconds") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("build still waiting past the limit")
	}
	if err := AdmitImagePull(context.Background(), func(string) {}); !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("image pull err = %v", err)
	}
}
