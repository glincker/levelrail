package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestEgressDryRunLogAppendListSweep(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	recs := []EgressDryRunRecord{
		{App: "web", QName: "old.test", SeenAt: now.Add(-48 * time.Hour)},
		{App: "web", QName: "a.test", SeenAt: now.Add(-3 * time.Minute)},
		{App: "web", QName: "b.test", SeenAt: now.Add(-2 * time.Minute)},
		{App: "web", QName: "c.test", SeenAt: now.Add(-time.Minute)},
		{App: "other", QName: "x.test", SeenAt: now},
	}
	if err := db.AppendEgressDryRun(ctx, recs); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListEgressDryRun(ctx, "web", 10)
	if err != nil || len(got) != 4 || got[0].QName != "c.test" {
		t.Fatalf("list = %+v, %v", got, err)
	}
	if removed, err := db.SweepEgressDryRun(ctx, now.Add(-24*time.Hour), 3); err != nil || removed != 2 {
		t.Fatalf("sweep removed %d, %v (want age 1 + cap 1)", removed, err)
	}
	got, _ = db.ListEgressDryRun(ctx, "web", 10)
	if len(got) != 2 {
		t.Fatalf("after sweep web has %+v", got)
	}
}

func TestEgressAllowPorts(t *testing.T) {
	cases := []struct {
		in      string
		port    int
		end     int
		wantErr bool
	}{
		{"443", 443, 0, false},
		{"8000-8009", 8000, 8009, false},
		{"8000-8010", 0, 0, true},
		{"90-80", 0, 0, true},
		{"0", 0, 0, true},
		{"70000", 0, 0, true},
		{"abc", 0, 0, true},
		{"80-", 0, 0, true},
	}
	for _, c := range cases {
		p, e, err := ParseEgressPortSpec(c.in, 10)
		if (err != nil) != c.wantErr || p != c.port || e != c.end {
			t.Errorf("%q = %d,%d,%v", c.in, p, e, err)
		}
	}
	if s := (ServiceEgressAllow{Port: 80, PortEnd: 90}).PortSpec(); s != "80-90" {
		t.Errorf("PortSpec = %q", s)
	}
}

func TestEgressDryRunNamesSurviveReopenAndTrim(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "levelrail.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old, first, last := now.Add(-48*time.Hour), now.Add(-3*time.Hour), now.Add(-time.Minute)
	if err := db.AppendEgressDryRun(ctx, []EgressDryRunRecord{
		{App: "web", QName: "old.test", SeenAt: old},
		{App: "web", QName: "a.test", SeenAt: first},
		{App: "web", QName: "a.test", SeenAt: last},
		{App: "web", QName: "a.test", SeenAt: last.Add(-time.Second)},
		{App: "other", QName: "x.test", SeenAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	got, err := db.ListEgressDryRunNames(ctx, "web", now.Add(-24*time.Hour))
	if err != nil || len(got) != 1 {
		t.Fatalf("names = %+v, %v", got, err)
	}
	if n := got[0]; n.QName != "a.test" || n.Count != 3 || !n.FirstSeen.Equal(first) || !n.LastSeen.Equal(last) {
		t.Fatalf("a.test = %+v", n)
	}
	if mark, err := db.EgressDryRunMark(ctx); err != nil || !mark.Equal(now) {
		t.Fatalf("mark = %v, %v", mark, err)
	}
	// The row cap on the raw log must not shrink the counters below its own cap.
	if _, err := db.SweepEgressDryRun(ctx, now.Add(-24*time.Hour), 100); err != nil {
		t.Fatal(err)
	}
	if got, _ = db.ListEgressDryRunNames(ctx, "web", time.Time{}); len(got) != 1 {
		t.Fatalf("retention should trim old.test: %+v", got)
	}
	if err := db.DeleteEgressDryRun(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got, _ = db.ListEgressDryRunNames(ctx, "web", time.Time{}); len(got) != 0 {
		t.Fatalf("deleted app keeps names: %+v", got)
	}
}
