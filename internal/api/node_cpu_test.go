package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/placement"
)

func TestReduceForStealShrinksUsableCPU(t *testing.T) {
	c := placement.Capacity{CPUMilli: placement.Measured(4000)}
	if got := reduceForSteal(c, 25, true); got.CPUMilli != placement.Measured(3000) {
		t.Fatalf("cpu = %+v", got.CPUMilli)
	}
	if got := reduceForSteal(c, 0, false); got.CPUMilli != c.CPUMilli {
		t.Fatal("unknown steal must leave capacity as reported")
	}
	var unknown placement.Capacity
	if got := reduceForSteal(unknown, 25, true); got.CPUMilli != unknown.CPUMilli {
		t.Fatal("unknown capacity stays unknown")
	}
}
