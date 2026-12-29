package reconcile

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// A node whose calls never return holds its own lane only, even with one worker.
func TestLanes_HungNodeSparesOtherNodes(t *testing.T) {
	for _, workers := range []int{1, 2} {
		t.Run(fmt.Sprintf("workers=%d", workers), func(t *testing.T) {
			lanes := NewLanes()
			release := make(chan struct{})
			defer close(release)
			hung := []*blockingApp{{name: "app/hung1", release: release}, {name: "app/hung2", release: release}, {name: "app/hung3", release: release}}
			healthy := make([]*countingController, 20)
			for i := range healthy {
				healthy[i] = &countingController{name: fmt.Sprintf("app/h%02d", i)}
				if i%2 == 0 {
					lanes.Set(healthy[i].name, "node-b")
				}
			}
			for _, h := range hung {
				lanes.Set(h.name, "node-a")
			}
			e := NewEngine(testLogger())
			e.SetWorkers(workers, time.Hour)
			e.SetKeyed(isApp)
			e.SetLanes(lanes)
			e.SetSource(func(context.Context) ([]Controller, error) {
				out := []Controller{hung[0], hung[1], hung[2]}
				for _, h := range healthy {
					out = append(out, h)
				}
				return out, nil
			})
			runEngine(t, e)

			waitFor(t, 2*time.Second, "healthy apps keep reconciling", func() bool {
				for _, h := range healthy {
					if h.calls.Load() < 2 {
						return false
					}
				}
				return true
			})
			if n := hung[0].calls.Load() + hung[1].calls.Load() + hung[2].calls.Load(); n != 1 {
				t.Errorf("hung node started %d runs, want 1 on its single lane worker", n)
			}
		})
	}
}

// At one worker a lane keeps the old contract: no per key cut, so a long
// Create or pull is never cut off and redone while the agent still runs it.
func TestLanes_OneWorkerHasNoKeyTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lanes := NewLanes()
		release := make(chan struct{})
		app := &blockingApp{name: "app/slow", release: release}
		lanes.Set(app.name, "node-a")
		e := NewEngine(testLogger())
		e.SetWorkers(1, 20*time.Millisecond)
		e.SetKeyed(isApp)
		e.SetLanes(lanes)
		e.SetSource(func(context.Context) ([]Controller, error) { return []Controller{app}, nil })
		runEngine(t, e)
		waitFor(t, 2*time.Second, "lane run started", func() bool { return app.calls.Load() > 0 })
		time.Sleep(150 * time.Millisecond)
		close(release)
		if n := app.cancelled.Load(); n != 0 {
			t.Fatalf("lane run cut %d times at one worker, want 0", n)
		}
	})
}

// A timer requeue racing a move to another lane must leave the name queued on one lane only.
func TestKeyQueue_RequeueRacingReleaseNeverQueuesTwice(t *testing.T) {
	ctx := context.Background()
	for range 500 {
		a := newKeyQueue(ctx, 0, 0, func(context.Context, Controller) {})
		b := newKeyQueue(ctx, 0, 0, func(context.Context, Controller) {})
		c := &countingController{name: "app/x"}
		a.add(c, time.Now())
		a.release(c.Name())
		a.add(c, time.Now())
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); a.requeue(c.Name(), time.Now()) }()
		go func() {
			defer wg.Done()
			if !a.release(c.Name()) {
				b.add(c, time.Now())
			}
		}()
		wg.Wait()
		_, inA := a.pending[c.Name()]
		_, inB := b.pending[c.Name()]
		if inA && inB {
			t.Fatal("name queued on two lanes at once")
		}
		a.close(0)
		b.close(0)
	}
}

// A node that leaves the fleet takes its idle lane and lane entries with it.
func TestLanes_RemovedNodeLaneIsClosedAndCounted(t *testing.T) {
	lanes := NewLanes()
	app := &countingController{name: "app/a"}
	lanes.Set(app.name, "node-a")
	e := NewEngine(testLogger())
	e.SetWorkers(1, time.Hour)
	e.SetKeyed(isApp)
	e.SetLanes(lanes)
	ctx := context.Background()
	e.SetSource(func(context.Context) ([]Controller, error) { return []Controller{app}, nil })
	e.ReconcileAll(ctx)
	waitFor(t, 2*time.Second, "lane run", func() bool { return app.calls.Load() > 0 })
	if q := e.Stats().Queue; q == nil || q.Lanes != 1 {
		t.Fatalf("queue stats = %+v, want one lane counted", q)
	}
	e.SetSource(func(context.Context) ([]Controller, error) { return nil, nil })
	waitFor(t, 2*time.Second, "lane closed", func() bool {
		e.ReconcileAll(ctx)
		e.qmu.Lock()
		defer e.qmu.Unlock()
		return len(e.laneQueues) == 0
	})
	if lanes.Of(app.name) != "" {
		t.Fatal("removed controller still has a lane")
	}
	e.stopQueue(0)
}
