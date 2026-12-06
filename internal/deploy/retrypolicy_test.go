package deploy

import (
	"testing"
	"time"
)

func TestRetryDelayDoublesAndSpreadsByJitter(t *testing.T) {
	base := 10 * time.Second
	if got := RetryDelay(1, base, 0); got != 10*time.Second {
		t.Fatalf("first = %v", got)
	}
	if got := RetryDelay(3, base, 0); got != 40*time.Second {
		t.Fatalf("third = %v", got)
	}
	if got := RetryDelay(2, base, 1); got != 40*time.Second {
		t.Fatalf("second at full jitter = %v, want 20s plus 100 percent", got)
	}
	if got := RetryDelay(99, base, 0); got != base<<9 {
		t.Fatalf("a huge retry number is capped, got %v", got)
	}
}
