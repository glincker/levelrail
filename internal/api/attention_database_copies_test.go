package api

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseCopyAttention(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := t.Context()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "orders", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddDatabaseCopy(ctx, "orders", "a", "node-b", "b"); err != nil {
		t.Fatal(err)
	}
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
	r, err := attentionViewerRequest(ctx, reader.ID, []string{AbilityRead})
	if err != nil {
		t.Fatal(err)
	}
	set := func(state string) {
		t.Helper()
		if err := db.SetDatabaseCopyStatus(ctx, "orders", "node-b", state, nil); err != nil {
			t.Fatal(err)
		}
	}
	listed := func(at time.Time) int { return len(rt.databaseCopyAttentionItems(r, []string{AbilityRead}, at)) }
	start := time.Now()

	set(store.DatabaseCopyNeedsReseed)
	if listed(start) != 1 {
		t.Fatal("needs_reseed is reported at once")
	}
	set(store.DatabaseCopyLagging)
	if listed(start) != 0 {
		t.Fatal("lagging waits")
	}
	if listed(start.Add(defaultAttentionCopyUnhealthyAfter)) != 1 {
		t.Fatal("lagging is reported after the wait")
	}
	it := rt.databaseCopyAttentionItems(r, []string{AbilityRead}, start.Add(defaultAttentionCopyUnhealthyAfter))[0]
	if it.Params["node"] != "node-b" || strings.Contains(it.Action, "databases copies") {
		t.Fatalf("item must name the node and no CLI command: %q %q", it.Params["node"], it.Action)
	}
	set(store.DatabaseCopyStreaming)
	if listed(start.Add(time.Hour)) != 0 {
		t.Fatal("a healthy copy gives nothing")
	}
	set(store.DatabaseCopyLagging)
	if listed(start.Add(time.Hour)) != 0 {
		t.Fatal("recovery restarts the wait")
	}

	set(store.DatabaseCopySeedingFailed)
	attachTestPolicy(t, db, "hide-orders", "Deny", AbilityRead, "database:orders", store.PrincipalTypeUser, reader.ID)
	if listed(start) != 0 {
		t.Fatal("a caller without the database sees nothing")
	}
}
