package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

type countingDiskUsager struct {
	calls int
	err   error
}

func (c *countingDiskUsager) DiskUsage(context.Context) (docker.DiskUsage, error) {
	c.calls++
	if c.err != nil {
		return docker.DiskUsage{}, c.err
	}
	return docker.DiskUsage{ImagesTotalBytes: int64(c.calls)}, nil
}

func TestCachedDiskUsager(t *testing.T) {
	inner := &countingDiskUsager{}
	cache := newCachedDiskUsager(inner, time.Minute)
	now := time.Unix(1000, 0)
	cache.now = func() time.Time { return now }
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		u, err := cache.DiskUsage(ctx)
		if err != nil || u.ImagesTotalBytes != 1 {
			t.Fatalf("call %d: got %+v, %v", i, u, err)
		}
	}
	if inner.calls != 1 {
		t.Fatalf("inner calls within ttl = %d, want 1", inner.calls)
	}

	now = now.Add(2 * time.Minute)
	if u, _ := cache.DiskUsage(ctx); u.ImagesTotalBytes != 2 || inner.calls != 2 {
		t.Fatalf("after ttl: got %+v, calls %d", u, inner.calls)
	}
}

func TestCachedDiskUsager_ErrorsNotCached(t *testing.T) {
	inner := &countingDiskUsager{err: errors.New("daemon down")}
	cache := newCachedDiskUsager(inner, time.Minute)
	for i := 0; i < 2; i++ {
		if _, err := cache.DiskUsage(context.Background()); err == nil {
			t.Fatal("want error")
		}
	}
	if inner.calls != 2 {
		t.Fatalf("inner calls = %d, want 2 (errors must not be cached)", inner.calls)
	}
}

func TestCachedDiskUsager_RepeatedFailuresBackOff(t *testing.T) {
	inner := &countingDiskUsager{err: errors.New("daemon slow")}
	cache := newCachedDiskUsager(inner, time.Minute)
	now := time.Unix(1000, 0)
	cache.now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		if _, err := cache.DiskUsage(context.Background()); err == nil {
			t.Fatal("want error")
		}
	}
	if inner.calls != 2 {
		t.Fatalf("inner calls while backing off = %d, want 2", inner.calls)
	}
	now = now.Add(2 * time.Minute)
	inner.err = nil
	if _, err := cache.DiskUsage(context.Background()); err != nil || inner.calls != 3 {
		t.Fatalf("after hold: err %v, calls %d", err, inner.calls)
	}
}

type hangingDiskUsager struct{ release chan struct{} }

func (h *hangingDiskUsager) DiskUsage(context.Context) (docker.DiskUsage, error) {
	<-h.release
	return docker.DiskUsage{}, nil
}

func TestCachedDiskUsager_HungFetchTimesOut(t *testing.T) {
	inner := &hangingDiskUsager{release: make(chan struct{})}
	defer close(inner.release)
	cache := newCachedDiskUsager(inner, time.Minute)
	cache.limits = func() (time.Duration, int) { return 20 * time.Millisecond, 3 }
	if _, err := cache.fetchGuarded(); err == nil {
		t.Fatal("a hung read must time out")
	}
}

func TestCachedDiskUsager_HeldValueExpires(t *testing.T) {
	cache := newCachedDiskUsager(&countingDiskUsager{}, time.Minute)
	now := time.Unix(1000, 0)
	cache.now = func() time.Time { return now }
	cache.limits = func() (time.Duration, int) { return time.Second, 3 }
	cache.recordLocked(docker.DiskUsage{ImagesTotalBytes: 7}, nil)
	now = now.Add(2 * time.Minute)
	if u, ok := cache.HeldDiskUsage(); !ok || u.ImagesTotalBytes != 7 {
		t.Fatalf("value inside 3x ttl must be held, got %+v %v", u, ok)
	}
	now = now.Add(2 * time.Minute)
	if _, ok := cache.HeldDiskUsage(); ok {
		t.Fatal("value older than 3x ttl must not be served")
	}
}
