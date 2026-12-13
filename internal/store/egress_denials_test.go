package store

import (
	"context"
	"testing"
	"time"
)

func TestEgressDenialsRetentionAndNewness(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	fresh, err := db.RecordEgressDenials(ctx, "web", []EgressDenialObservation{{Host: "1.1.1.1", Port: 443, Proto: "tcp", Count: 3}}, now)
	if err != nil || len(fresh) != 1 {
		t.Fatalf("first record fresh=%v err=%v", fresh, err)
	}
	fresh, _ = db.RecordEgressDenials(ctx, "web", []EgressDenialObservation{{Host: "1.1.1.1", Port: 443, Proto: "tcp", Count: 2}}, now.Add(time.Hour))
	if len(fresh) != 0 {
		t.Fatalf("repeat destination reported as new: %v", fresh)
	}
	list, _ := db.ListEgressDenials(ctx, "web", 10)
	if len(list) != 1 || list[0].Count != 5 || list[0].Verdict != "deny" {
		t.Fatalf("list = %+v", list)
	}
	for i, h := range []string{"2.2.2.2", "3.3.3.3", "4.4.4.4"} {
		_, _ = db.RecordEgressDenials(ctx, "web", []EgressDenialObservation{{Host: h, Port: 80, Proto: "tcp", Count: 1}}, now.Add(time.Duration(i+2)*time.Hour))
	}
	if err := db.SweepEgressDenials(ctx, now, 2); err != nil {
		t.Fatal(err)
	}
	list, _ = db.ListEgressDenials(ctx, "web", 10)
	if len(list) != 2 || list[0].Host != "4.4.4.4" {
		t.Fatalf("row cap kept %+v", list)
	}
}
