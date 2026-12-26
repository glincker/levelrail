package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestNodeBaselineAcceptKeepsUnknownSections(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	if err := db.SaveNode(ctx, Node{ID: "node_1", Name: "n1", Status: NodeStatusPending, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	save := func(s NodeSnapshot) NodeBaseline {
		t.Helper()
		if err := db.SaveNodeSnapshot(ctx, "node_1", s, now); err != nil {
			t.Fatal(err)
		}
		b, err := db.GetNodeBaseline(ctx, "node_1")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	first := save(NodeSnapshot{"sshd": {Known: true, Data: json.RawMessage(`{"hash":"a"}`)}})
	if first.Accepted != nil {
		t.Fatalf("accepted before accept = %v", first.Accepted)
	}
	if err := db.AcceptNodeBaseline(ctx, "node_1", first.Revision, "root", now); err != nil {
		t.Fatal(err)
	}
	second := save(NodeSnapshot{"sshd": {}})
	if err := db.AcceptNodeBaseline(ctx, "node_1", first.Revision, "root", now); !errors.Is(err, ErrNodeBaselineChanged) {
		t.Fatalf("stale accept = %v", err)
	}
	if err := db.AcceptNodeBaseline(ctx, "node_1", second.Revision, "root", now); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetNodeBaseline(ctx, "node_1")
	if err != nil || !got.Accepted["sshd"].Known || got.AcceptedBy != "root" {
		t.Fatalf("baseline = %+v, err = %v", got, err)
	}
}
