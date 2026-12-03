package application

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
)

func TestGateWaitWakesAtWindowEnd(t *testing.T) {
	cfg := deploysafety.Effective{SuccessThreshold: 2, StableWindow: 10 * time.Second}
	tick := time.Second
	cases := []struct {
		name   string
		passes int
		since  time.Duration
		want   time.Duration
	}{
		{"far from end", 2, 5 * time.Second, tick},
		{"inside last tick", 2, 9600 * time.Millisecond, 400 * time.Millisecond},
		{"passes missing", 1, 9600 * time.Millisecond, tick},
		{"window over", 2, 11 * time.Second, tick},
	}
	for _, c := range cases {
		if got := gateWait(tick, c.passes, cfg, c.since); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}
