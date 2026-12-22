package nodemove

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestProgressCountsAndOmitsUnknownTotal(t *testing.T) {
	now := time.Unix(1000, 0)
	r := NewRunner(nil, nil, Config{}, nil, WithClock(func() time.Time { return now }))
	ctx, done := r.measure(context.Background(), &store.NodeMove{ID: "mv_1"})
	count := ByteCounter(ctx)

	count(100)
	now = now.Add(10 * time.Second)
	if p, ok := r.Progress("mv_1"); !ok || p != (Progress{BytesCopied: 100}) {
		t.Fatalf("Progress() = %+v, %v, want only bytes copied", p, ok)
	}
	v, _ := r.meters.Load("mv_1")
	v.(*meter).total.Store(400)
	count(100)
	if p, _ := r.Progress("mv_1"); p != (Progress{BytesCopied: 200, TotalBytes: 400, SecondsLeft: 10}) {
		t.Fatalf("Progress() = %+v", p)
	}
	count(300)
	if p, _ := r.Progress("mv_1"); p != (Progress{BytesCopied: 500}) {
		t.Fatalf("Progress() past the total = %+v, want it omitted", p)
	}
	done()
	if _, ok := r.Progress("mv_1"); ok {
		t.Fatal("Progress() still reported after the copy ended")
	}
}
