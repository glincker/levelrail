package prpreview

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestQueueOrderAndPosition(t *testing.T) {
	rows := []store.PreviewEnvironment{
		{ID: "b", Status: store.PreviewStatusLimitReached, CreatedAt: "2"},
		{ID: "live", Status: store.PreviewStatusActive, CreatedAt: "0"},
		{ID: "a", Status: store.PreviewStatusLimitReached, CreatedAt: "1"},
		{ID: "fork", Status: store.PreviewStatusLimitReached, CreatedAt: "0", IsFork: true},
	}
	q := Queue(rows, func(p store.PreviewEnvironment) bool { return !p.IsFork })
	if len(q) != 2 || q[0].ID != "a" || q[1].ID != "b" {
		t.Fatalf("queue %+v", q)
	}
	if got := Ahead(q, &rows[0]); got != 1 {
		t.Fatalf("ahead of b = %d", got)
	}
	if got := Ahead(q, nil); got != 2 {
		t.Fatalf("ahead of new = %d", got)
	}
}
