package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSpendActionLinkPruneGrace(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_700_000_000, 0)
	if _, err := st.SpendActionLink(ctx, "old", now.Add(-time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SpendActionLink(ctx, "recent", now.Add(-time.Minute), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SpendActionLink(ctx, "other", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if seen, _ := st.ActionLinkSpent(ctx, "recent"); !seen {
		t.Fatal("row inside the grace window was pruned")
	}
	if seen, _ := st.ActionLinkSpent(ctx, "old"); seen {
		t.Fatal("row past the grace window was kept")
	}
}
