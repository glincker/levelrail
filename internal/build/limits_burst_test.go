package build

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

// burstBuilder tracks concurrency and start order; each build blocks until its gate is opened.
type burstBuilder struct {
	mu      sync.Mutex
	cur     int
	peak    int
	order   []string
	gates   map[string]chan error
	started chan string
}

func newBurstBuilder() *burstBuilder {
	return &burstBuilder{gates: map[string]chan error{}, started: make(chan string, 64)}
}

func (b *burstBuilder) gate(tag string) chan error {
	b.mu.Lock()
	defer b.mu.Unlock()
	g := b.gates[tag]
	if g == nil {
		g = make(chan error, 1)
		b.gates[tag] = g
	}
	return g
}

func (b *burstBuilder) run(ctx context.Context, tag string) (*Result, error) {
	b.mu.Lock()
	b.cur++
	b.peak = max(b.peak, b.cur)
	b.order = append(b.order, tag)
	b.mu.Unlock()
	b.started <- tag
	defer func() { b.mu.Lock(); b.cur--; b.mu.Unlock() }()
	select {
	case err := <-b.gate(tag):
		if err != nil {
			return nil, err
		}
		return &Result{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (b *burstBuilder) Build(ctx context.Context, r Request, _ func(ProgressEvent)) (*Result, error) {
	return b.run(ctx, r.Tag)
}

func (b *burstBuilder) BuildRailpack(ctx context.Context, r RailpackRequest, _ func(ProgressEvent)) (*Result, error) {
	return b.run(ctx, r.Tag)
}

// queueBurst submits n builds one at a time so arrival order is known.
func queueBurst(t *testing.T, l *Limiter, n int, ctxs map[int]context.Context) (*sync.WaitGroup, []error) {
	t.Helper()
	wg := &sync.WaitGroup{}
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		ctx := context.Background()
		if c, ok := ctxs[i]; ok {
			ctx = c
		}
		wg.Add(1)
		go func(i int, ctx context.Context) {
			defer wg.Done()
			_, errs[i] = l.Build(ctx, Request{Tag: fmt.Sprintf("reg/app%02d:x", i)}, nil)
		}(i, ctx)
		want := i
		waitFor(t, func() bool { w, r := l.Queued(); return w+r == want+1 })
	}
	return wg, errs
}

func TestLimiterBurstOfThirtyHonorsCapAndFIFO(t *testing.T) {
	b := newBurstBuilder()
	l := NewLimiter(b, fixed(Limits{MaxConcurrent: 2}))
	const n = 30
	wg, errs := queueBurst(t, l, n, nil)
	// Finish the oldest running build, then wait for exactly one start, so start order is deterministic.
	running := []string{<-b.started, <-b.started}
	for i := 0; i < n; i++ {
		b.gate(running[0]) <- nil
		running = running[1:]
		if i < n-2 {
			running = append(running, <-b.started)
		}
		b.mu.Lock()
		cur := b.cur
		b.mu.Unlock()
		if cur > 2 {
			t.Fatalf("running %d exceeds cap 2", cur)
		}
	}
	wg.Wait()
	for i, e := range errs {
		if e != nil {
			t.Fatalf("build %d: %v", i, e)
		}
	}
	if b.peak > 2 {
		t.Fatalf("peak %d exceeds cap 2", b.peak)
	}
	for i, tag := range b.order {
		if want := fmt.Sprintf("reg/app%02d:x", i); tag != want {
			t.Fatalf("start %d = %s, want %s (not FIFO)", i, tag, want)
		}
	}
	if w, r := l.Queued(); w != 0 || r != 0 {
		t.Fatalf("leaked slots waiting=%d running=%d", w, r)
	}
}

func TestLimiterFailedAndCanceledBuildsFreeTheirSlot(t *testing.T) {
	b := newBurstBuilder()
	l := NewLimiter(b, fixed(Limits{MaxConcurrent: 1}))
	cctx, cancel := context.WithCancel(context.Background())
	// build 0 runs and fails, build 1 is cancelled while queued, build 2 must still get the slot.
	wg, errs := queueBurst(t, l, 3, map[int]context.Context{1: cctx})
	if tag := <-b.started; tag != "reg/app00:x" {
		t.Fatalf("first start %s", tag)
	}
	cancel()
	waitFor(t, func() bool { w, _ := l.Queued(); return w == 1 })
	b.gate("reg/app00:x") <- errors.New("boom")
	if tag := <-b.started; tag != "reg/app02:x" {
		t.Fatalf("slot went to %s, want app02", tag)
	}
	b.gate("reg/app02:x") <- nil
	wg.Wait()
	if errs[0] == nil || !errors.Is(errs[1], context.Canceled) || errs[2] != nil {
		t.Fatalf("errs = %v", errs)
	}
	if w, r := l.Queued(); w != 0 || r != 0 {
		t.Fatalf("leaked slots waiting=%d running=%d", w, r)
	}
}

func TestLimiterLoweredCapAppliesToNextStart(t *testing.T) {
	b := newBurstBuilder()
	var capNow atomic.Int32
	capNow.Store(2)
	l := NewLimiter(b, func(context.Context, string) Limits { return Limits{MaxConcurrent: int(capNow.Load())} })
	wg, _ := queueBurst(t, l, 4, nil) // 0 and 1 run, 2 and 3 wait
	<-b.started
	<-b.started
	capNow.Store(1)
	late := make(chan error, 1)
	go func() { _, err := l.Build(context.Background(), Request{Tag: "reg/late:x"}, nil); late <- err }()
	waitFor(t, func() bool { w, _ := l.Queued(); return w == 3 })
	b.gate("reg/app00:x") <- nil
	// one slot freed but the cap is now 1 and build 1 still runs: nothing new may start.
	waitFor(t, func() bool { _, r := l.Queued(); return r == 1 })
	select {
	case tag := <-b.started:
		t.Fatalf("%s started above the lowered cap", tag)
	default:
	}
	b.gate("reg/app01:x") <- nil
	for _, tag := range []string{"reg/app02:x", "reg/app03:x", "reg/late:x"} {
		if got := <-b.started; got != tag {
			t.Fatalf("started %s, want %s", got, tag)
		}
		b.gate(tag) <- nil
	}
	wg.Wait()
	if err := <-late; err != nil {
		t.Fatal(err)
	}
	if b.peak > 2 {
		t.Fatalf("peak %d", b.peak)
	}
}
