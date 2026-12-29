package api

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type countingChanges struct {
	v2ChangeStore
	reads atomic.Int32
}

func (c *countingChanges) CurrentResourceVersion(context.Context) (int64, error) { return 7, nil }

func (c *countingChanges) ResourceChangesSince(context.Context, string, int64, int) ([]store.ResourceChange, error) {
	c.reads.Add(1)
	return nil, nil
}

func TestWatchFeed_ReadsOncePerTick(t *testing.T) {
	src := &countingChanges{}
	f := newWatchFeed(src, v2WatchConfig{Buffer: 8, PollInterval: time.Hour, WriteTimeout: time.Second})
	defer f.subscribe()()
	read := func() {
		var wg sync.WaitGroup
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if head, _, err := f.read(context.Background(), 3); err != nil || head != 7 {
					t.Errorf("read = %d, %v", head, err)
				}
			}()
		}
		wg.Wait()
	}
	read()
	tick := f.next()
	f.advance()
	select {
	case <-tick:
	default:
		t.Fatal("advance did not wake the streams")
	}
	read()
	if got := src.reads.Load(); got != 2 {
		t.Fatalf("store reads = %d, want one per tick", got)
	}
}
