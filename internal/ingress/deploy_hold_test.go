package ingress

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func waitAsync(d *DeployHolds, app string) <-chan struct {
	dial string
	err  error
} {
	out := make(chan struct {
		dial string
		err  error
	}, 1)
	go func() {
		dial, _, err := d.wait(context.Background(), app)
		out <- struct {
			dial string
			err  error
		}{dial, err}
	}()
	return out
}

func waiters(d *DeployHolds, app string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if h := d.holds[app]; h != nil {
		return h.waiting
	}
	return 0
}

func TestDeployHoldReleasesOnlyOntoTheNewRelease(t *testing.T) {
	d := NewDeployHolds()
	var probes atomic.Int32
	d.answers = func(string) bool { return probes.Add(1) > 1 } // running, not listening yet
	d.Begin("web", time.Minute, 1)
	early := d.BeginPass() // still sees the old container
	got := waitAsync(d, "web")
	for waiters(d, "web") == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, _, err := d.wait(context.Background(), "web"); !errors.Is(err, errDeployHoldFull) {
		t.Fatalf("request over the limit: err = %v, want full", err)
	}
	d.Stopped("web")
	early.Release("web", "old:1")
	if !d.Active("web") {
		t.Fatal("a pass begun before the stop ended the hold")
	}
	d.BeginPass().Release("web", "new:2")
	if r := <-got; r.err != nil || r.dial != "new:2" {
		t.Fatalf("waiter resumed with %q, %v, want new:2", r.dial, r.err)
	}
	if probes.Load() < 2 {
		t.Fatal("resumed before the new release answered")
	}
	if _, held, _ := d.wait(context.Background(), "web"); held {
		t.Fatal("still held after release")
	}
}

func TestDeployHoldEndsAtItsFirstDeadline(t *testing.T) {
	d := NewDeployHolds()
	d.Begin("web", 40*time.Millisecond, 5)
	d.Begin("web", time.Hour, 5) // a retry must not extend it
	if _, _, err := d.wait(context.Background(), "web"); !errors.Is(err, errDeployHoldExpired) {
		t.Fatalf("err = %v, want expired", err)
	}
	if d.Active("web") {
		t.Fatal("hold outlived its deadline")
	}
	d.Begin("off", 0, 5)
	if d.Active("off") {
		t.Fatal("a zero window must turn holding off")
	}
}

func TestDeployHoldSecondStopDiscardsTheEarlierRelease(t *testing.T) {
	d := NewDeployHolds()
	probing, answer := make(chan struct{}), make(chan struct{})
	d.answers = func(dial string) bool {
		if dial == "restored:1" {
			close(probing)
			<-answer
		}
		return true
	}
	d.Begin("web", time.Minute, 1)
	d.Stopped("web")
	first := d.BeginPass()
	first.Release("web", "restored:1")
	<-probing
	d.Begin("web", time.Minute, 1) // the retry stops the restored release
	d.Stopped("web")
	first.Release("web", "restored:1")
	got := waitAsync(d, "web")
	// Release only once the request is really waiting, or it finds no hold.
	for waiters(d, "web") == 0 {
		time.Sleep(time.Millisecond)
	}
	close(answer)
	d.BeginPass().Release("web", "new:2")
	if r := <-got; r.err != nil || r.dial != "new:2" {
		t.Fatalf("waiter resumed with %q, %v, want new:2", r.dial, r.err)
	}
}

func TestDeployHoldDropsExpiredEntries(t *testing.T) {
	d := NewDeployHolds()
	now := time.Now()
	d.now = func() time.Time { return now }
	d.Begin("web", time.Second, 1)
	d.Stopped("web")
	now = now.Add(2 * time.Second)
	if d.BeginPass().Has("web") || len(d.holds) != 0 {
		t.Fatalf("expired hold survived the pass: %v", d.holds)
	}
}
