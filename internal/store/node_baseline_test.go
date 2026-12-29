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

func TestAcceptNodeBaselineRefusesAStaleRevision(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveNode(ctx, Node{ID: "n1", Name: "n1", Status: NodeStatusPending, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	if err := db.SaveNodeSnapshot(ctx, "n1", NodeSnapshot{"sshd": {Known: true, Data: []byte(`{}`)}}, time.Now()); err != nil {
		t.Fatalf("save: %v", err)
	}
	shown, err := db.GetNodeBaseline(ctx, "n1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if err := db.AcceptNodeBaseline(ctx, "n1", shown.Revision, "a", time.Now()); err != nil {
		t.Fatalf("accept: %v", err)
	}
	// Someone else accepted since this revision was shown.
	if err := db.AcceptNodeBaseline(ctx, "n1", shown.Revision, "b", time.Now()); !errors.Is(err, ErrNodeBaselineChanged) {
		t.Fatalf("stale accept = %v, want ErrNodeBaselineChanged", err)
	}
}

func TestLocalNodeBaselineNeedsNoNodeRow(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveNodeSnapshot(ctx, LocalNodeBaselineID, NodeSnapshot{"sshd": {Known: true, Data: []byte(`{}`)}}, time.Now()); err != nil {
		t.Fatalf("save: %v", err)
	}
	b, err := db.GetNodeBaseline(ctx, LocalNodeBaselineID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if err := db.AcceptNodeBaseline(ctx, LocalNodeBaselineID, b.Revision, "a", time.Now()); err != nil {
		t.Fatalf("accept: %v", err)
	}
	rows, err := db.ListNodeBaselines(ctx)
	if err != nil || len(rows) != 1 || rows[0].Accepted == nil {
		t.Fatalf("rows = %+v, err %v", rows, err)
	}
}
