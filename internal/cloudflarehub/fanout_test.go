package cloudflarehub

import (
	"context"
	"testing"
	"time"
)

func TestAcquireFanoutHonoursSharedCap(t *testing.T) {
	var held []func()
	for range FanoutLimit() {
		rel, err := AcquireFanout(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, rel)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := AcquireFanout(ctx); err == nil {
		t.Fatal("slot beyond the cap was granted")
	}
	held[0]()
	rel, err := AcquireFanout(context.Background())
	if err != nil {
		t.Fatalf("freed slot not reusable: %v", err)
	}
	rel()
	for _, h := range held[1:] {
		h()
	}
}
