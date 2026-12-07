package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNodeProviderLinks(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"n1", "n2"} {
		if err := db.SaveNode(ctx, testNode(id, "worker-"+id)); err != nil {
			t.Fatalf("SaveNode() error = %v", err)
		}
	}
	l := NodeProviderLink{NodeID: "n1", AccountID: "a1", Provider: "hostinger", MachineID: "m1", LastState: "running"}
	if err := db.SaveNodeProviderLink(ctx, l); err != nil {
		t.Fatalf("SaveNodeProviderLink() error = %v", err)
	}
	other := NodeProviderLink{NodeID: "n2", AccountID: "a1", Provider: "hostinger", MachineID: "m1"}
	if err := db.SaveNodeProviderLink(ctx, other); !errors.Is(err, ErrNodeProviderLinkConflict) {
		t.Fatalf("second node on one machine error = %v, want conflict", err)
	}
	if err := db.TouchNodeProviderLink(ctx, "a1", "m1", "stopped", time.Now()); err != nil {
		t.Fatalf("Touch error = %v", err)
	}
	if err := db.SetNodeProviderOwnedRules(ctx, "n1", `[{"id":"9"}]`); err != nil {
		t.Fatalf("SetNodeProviderOwnedRules() error = %v", err)
	}
	got, err := db.GetNodeProviderLink(ctx, "n1")
	if err != nil || got.LastState != "stopped" || got.LastSeenAt == nil || got.OwnedFirewallRules != `[{"id":"9"}]` {
		t.Fatalf("GetNodeProviderLink() = %+v, %v", got, err)
	}
	list, err := db.ListNodeProviderLinks(ctx, "a1")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListNodeProviderLinks() = %d rows, %v", len(list), err)
	}
	if gone, err := db.DeleteNodeProviderLink(ctx, "n1"); err != nil || !gone {
		t.Fatalf("Delete error = %v", err)
	}
	if _, err := db.GetNodeProviderLink(ctx, "n1"); !errors.Is(err, ErrNodeProviderLinkNotFound) {
		t.Fatalf("Get after delete error = %v", err)
	}
}
