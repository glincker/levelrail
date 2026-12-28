package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/janitor"
)

func TestNodeImageInstanceWithheldByKeepList(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	rt.janitorStore = db
	want := rt.summaryInstanceID(ctx)
	if got := rt.nodeImageInstance(ctx); got != want || want == "" {
		t.Fatalf("instance = %q, want a non-empty %q without a keep list", got, want)
	}
	p := janitor.DefaultPolicy()
	p.KeepImages = []string{"ghcr.io/acme/*"}
	if err := janitor.SavePolicy(ctx, db, p, "t", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := rt.nodeImageInstance(ctx); got != "" {
		t.Fatalf("instance = %q, want none so the node removes no image", got)
	}
}
