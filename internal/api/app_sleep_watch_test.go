package api

import (
	"context"
	"testing"
	"time"
)

func TestWakeWatchesSharesOnePollPerWake(t *testing.T) {
	var g wakeWatches
	started := make(chan context.Context, 4)
	start := func(ctx context.Context, _ *wakeWatch) { started <- ctx }
	key := wakeWatchKey{app: "web", routed: "web"}
	now := time.Now()
	first, leaveFirst := g.join(key, now, start)
	second, leaveSecond := g.join(key, now.Add(-time.Millisecond), start)
	if first != second {
		t.Fatal("waiters of one wake got separate polls")
	}
	ctx := <-started
	leaveFirst()
	if ctx.Err() != nil {
		t.Fatal("poll cancelled while a waiter remains")
	}
	leaveSecond()
	if ctx.Err() == nil || len(g.active) != 0 {
		t.Fatalf("poll left running: err=%v active=%d", ctx.Err(), len(g.active))
	}
	_, leaveOld := g.join(key, now, start)
	newer, leaveNew := g.join(key, now.Add(time.Minute), start)
	defer leaveNew()
	leaveOld()
	if g.active[key] != newer {
		t.Fatal("leaving an older wake removed the newer poll")
	}
}
