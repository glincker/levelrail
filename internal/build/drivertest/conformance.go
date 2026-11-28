package drivertest

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

// Bounds on how long the suite waits on a driver, not product settings.
const (
	buildWait  = 30 * time.Second
	quietPause = 150 * time.Millisecond
)

// Subject is one driver under test with the requests the suite runs against it.
type Subject struct {
	Driver build.Driver
	// Request is a build that succeeds.
	Request build.Request
	// SlowRequest is a build that runs long enough to be cancelled mid way.
	SlowRequest build.Request
	// FailRequest, when its Tag is set, is a build that must fail.
	FailRequest build.Request
	// Secret is the value of the secret carried by Request; it must never appear in events.
	Secret string
	// Working, when set, reports how many builds still have work running.
	Working func() int
}

// Factory builds a fresh Subject for one subtest.
type Factory func(t *testing.T) Subject

type recorder struct {
	mu     sync.Mutex
	events []build.ProgressEvent
	first  chan struct{}
	once   sync.Once
}

func newRecorder() *recorder { return &recorder{first: make(chan struct{})} }

func (r *recorder) add(ev build.ProgressEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
	r.once.Do(func() { close(r.first) })
}

func (r *recorder) snapshot() []build.ProgressEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]build.ProgressEvent(nil), r.events...)
}

// Conformance runs the acceptance checks every build driver must pass.
func Conformance(t *testing.T, factory Factory) {
	t.Helper()
	t.Run("describe", func(t *testing.T) {
		info := factory(t).Driver.Describe()
		if strings.TrimSpace(info.Name) == "" {
			t.Fatal("driver name is empty")
		}
		c := info.Capabilities
		if !c.Cancel {
			t.Error("driver must support cancel")
		}
		if c.Platforms == nil {
			t.Error("platforms must be a list, not nil")
		}
		for _, p := range c.Platforms {
			if parts := strings.Split(p, "/"); len(parts) < 2 || parts[0] == "" || parts[1] == "" {
				t.Errorf("platform %q is not os/arch", p)
			}
		}
	})

	t.Run("successful build emits ordered paired stages", func(t *testing.T) {
		s := factory(t)
		rec := newRecorder()
		res := runBuild(t, s.Driver, s.Request, rec)
		if res == nil || res.Tag == "" {
			t.Fatalf("result has no image tag: %+v", res)
		}
		if err := ValidateProgress(rec.snapshot(), s.Driver.Describe().Capabilities); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("no events after the terminal frame", func(t *testing.T) {
		s := factory(t)
		rec := newRecorder()
		runBuild(t, s.Driver, s.Request, rec)
		n := len(rec.snapshot())
		time.Sleep(quietPause)
		if got := len(rec.snapshot()); got != n {
			t.Fatalf("%d events arrived after Build returned", got-n)
		}
	})

	t.Run("failed build returns an error and no result", func(t *testing.T) {
		s := factory(t)
		if s.FailRequest.Tag == "" {
			t.Skip("no failing request supplied")
		}
		ctx, cancel := context.WithTimeout(context.Background(), buildWait)
		defer cancel()
		res, err := s.Driver.Build(ctx, s.FailRequest, newRecorder().add)
		if err == nil || res != nil {
			t.Fatalf("want error and nil result, got %v and %v", res, err)
		}
	})

	t.Run("secrets never appear in events", func(t *testing.T) {
		s := factory(t)
		if s.Secret == "" {
			t.Skip("no secret supplied")
		}
		rec := newRecorder()
		runBuild(t, s.Driver, s.Request, rec)
		for i, ev := range rec.snapshot() {
			for _, f := range []string{ev.Step, ev.Log, ev.Error, ev.StageLabel, ev.CacheWarning} {
				if strings.Contains(f, s.Secret) {
					t.Fatalf("event %d leaks the secret value", i)
				}
			}
		}
	})

	t.Run("cancel stops the work before Build returns", func(t *testing.T) {
		s := factory(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rec := newRecorder()
		type out struct {
			res *build.Result
			err error
		}
		done := make(chan out, 1)
		go func() {
			res, err := s.Driver.Build(ctx, s.SlowRequest, rec.add)
			done <- out{res, err}
		}()
		select {
		case <-rec.first:
		case <-time.After(buildWait):
			t.Fatal("slow build produced no event")
		}
		cancel()
		var o out
		select {
		case o = <-done:
		case <-time.After(buildWait):
			t.Fatal("Build did not return after cancel")
		}
		if o.res != nil || !errors.Is(o.err, context.Canceled) {
			t.Fatalf("want canceled error and no result, got %v and %v", o.res, o.err)
		}
		if s.Working != nil {
			if n := s.Working(); n != 0 {
				t.Fatalf("%d builds still working after Build returned", n)
			}
		}
		n := len(rec.snapshot())
		time.Sleep(quietPause)
		if got := len(rec.snapshot()); got != n {
			t.Fatalf("%d events arrived after Build returned", got-n)
		}
	})
}

func runBuild(t *testing.T, d build.Driver, req build.Request, rec *recorder) *build.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), buildWait)
	defer cancel()
	res, err := d.Build(ctx, req, rec.add)
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	return res
}
