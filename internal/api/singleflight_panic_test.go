package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// joinSignalCtx reports when a waiter reaches its select on Done.
type joinSignalCtx struct {
	context.Context
	joined chan struct{}
}

func (c joinSignalCtx) Done() <-chan struct{} {
	select {
	case c.joined <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func TestSharedReadPanicReleasesWaiters(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// panicWithWaiter holds a leader inside its read until a second caller has joined it.
	panicWithWaiter := func(t *testing.T, call func(context.Context, func()) error) error {
		t.Helper()
		started, release := make(chan struct{}), make(chan struct{})
		leader := make(chan any, 1)
		go func() {
			defer func() { leader <- recover() }()
			_ = call(ctx, func() {
				close(started)
				<-release
				panic("boom")
			})
		}()
		<-started
		joined := make(chan struct{}, 1)
		waiter := make(chan error, 1)
		go func() { waiter <- call(joinSignalCtx{ctx, joined}, func() {}) }()
		<-joined
		close(release)
		if p := <-leader; p == nil {
			t.Error("leader panic was swallowed")
		}
		return <-waiter
	}

	t.Run("user load", func(t *testing.T) {
		m := &userCache{users: map[string]store.User{}}
		call := func(ctx context.Context, before func()) error {
			_, err := m.load(ctx, "u1", func(context.Context, string) (*store.User, error) {
				before()
				return &store.User{ID: "u1"}, nil
			})
			return err
		}
		if err := panicWithWaiter(t, call); !errors.Is(err, errSharedRead) {
			t.Fatalf("waiter err = %v", err)
		}
		if err := call(ctx, func() {}); err != nil {
			t.Fatalf("next read: %v", err)
		}
	})

	t.Run("memo read", func(t *testing.T) {
		m := &userCache{}
		call := func(ctx context.Context, before func()) error {
			_, err := memoRead(ctx, m, "k",
				func() (int, bool) { return 0, false },
				func(int) bool { return false },
				func(int) {},
				keepValue[int],
				func(context.Context) (int, error) { before(); return 1, nil })
			return err
		}
		if err := panicWithWaiter(t, call); err != nil {
			t.Fatalf("waiter must read again, got %v", err)
		}
	})

	t.Run("flight group", func(t *testing.T) {
		g := newFlightGroup(1)
		_, err := g.do(ctx, "k", time.Minute, func(context.Context) (any, error) { panic("boom") })
		if err == nil || ctx.Err() != nil {
			t.Fatalf("err = %v, ctx = %v", err, ctx.Err())
		}
		v, err := g.do(ctx, "k", time.Minute, func(context.Context) (any, error) { return "ok", nil })
		if err != nil || v != "ok" {
			t.Fatalf("got %v %v", v, err)
		}
	})
}
