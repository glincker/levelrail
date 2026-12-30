package speedcheck

import (
	"context"
	"testing"
	"time"
)

func TestRun(t *testing.T) {
	took := func(d time.Duration) Probe {
		return func(context.Context) (time.Duration, error) { return d, nil }
	}
	hang := func(ctx context.Context) (time.Duration, error) { <-ctx.Done(); return 0, ctx.Err() }
	got := Run(context.Background(), []Job{
		{Kind: Write, Mac: took(time.Second), VM: took(5 * time.Second)},
		{Kind: Lookup, Mac: took(time.Millisecond), VM: took(9 * time.Millisecond)},
		{Kind: Download, Mac: took(time.Second), VM: hang},
	}, Limits{Ratio: 3, Floor: 100 * time.Millisecond, Timeout: 20 * time.Millisecond})
	if got[0].Slow != "vm" || got[1].Slow != "" || got[2].Error == "" {
		t.Fatalf("got %+v", got)
	}
}
