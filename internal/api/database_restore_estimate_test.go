package api

import (
	"testing"
	"time"
)

func TestMedianDuration(t *testing.T) {
	if _, ok := medianDuration(nil); ok {
		t.Error("no past restore must be unknown")
	}
	odd, _ := medianDuration([]time.Duration{time.Hour, time.Second, time.Minute})
	even, _ := medianDuration([]time.Duration{4 * time.Second, 2 * time.Second})
	if odd != time.Minute || even != 3*time.Second {
		t.Errorf("median = %v, %v", odd, even)
	}
}
