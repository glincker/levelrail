package startupgate

import (
	"testing"
	"time"
)

func TestGateHoldsLivenessUntilPass(t *testing.T) {
	g := New()
	now := time.Now()
	if g.Open("web-1") {
		t.Fatal("open before any probe")
	}
	if st := g.Observe("web-1", false, 3, now); st != Starting || g.Open("web-1") {
		t.Fatalf("state = %v, want Starting with liveness held", st)
	}
	if st := g.Observe("web-1", true, 3, now); st != Started || !g.Open("web-1") {
		t.Fatalf("state = %v, want Started with liveness open", st)
	}
	if st := g.Observe("web-1", false, 3, now); st != Started {
		t.Fatalf("a later failure is liveness's job, got %v", st)
	}
}

func TestGateFailsAfterBudgetAndResets(t *testing.T) {
	g := New()
	now := time.Now()
	g.Observe("web-1", false, 2, now)
	if st := g.Observe("web-1", false, 2, now); st != Failed {
		t.Fatalf("state = %v, want Failed on the second miss", st)
	}
	g.Reset("web-1")
	if st := g.Observe("web-1", false, 2, now); st != Starting {
		t.Fatalf("reset must restart the budget, got %v", st)
	}
	if st := g.Observe("web-2", false, 0, now); st != Starting {
		t.Fatalf("a zero budget never gives up, got %v", st)
	}
}

func TestGateDue(t *testing.T) {
	g := New()
	now := time.Now()
	if !g.Due("web-1", now, time.Second) {
		t.Fatal("first probe is always due")
	}
	g.Observe("web-1", false, 3, now)
	if g.Due("web-1", now.Add(500*time.Millisecond), time.Second) {
		t.Fatal("not due inside the interval")
	}
	if !g.Due("web-1", now.Add(time.Second), time.Second) {
		t.Fatal("due after the interval")
	}
	g.Observe("web-1", true, 3, now)
	if g.Due("web-1", now.Add(time.Hour), time.Second) {
		t.Fatal("a started container needs no startup probe")
	}
}
