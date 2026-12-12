package abuse

import (
	"testing"
	"time"
)

func TestLimiter_ZeroBurstStillAllowsFirstRequest(t *testing.T) {
	clk := &fakeClock{}
	l := NewLimiter(1000, 4, time.Minute, clk.now)
	if ok, _ := l.Allow(ip("2.2.2.2"), 1, 0); !ok {
		t.Fatal("first request refused with a zero burst")
	}
	if ok, _ := l.Allow(ip("2.2.2.2"), 1, 0); ok {
		t.Fatal("second immediate request allowed")
	}
}
