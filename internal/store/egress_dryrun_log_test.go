package store

import (
	"context"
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
	t.Setenv(egressMaxPortSpanEnv, "10")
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
		p, e, err := ParseEgressPortSpec(c.in)
		if (err != nil) != c.wantErr || p != c.port || e != c.end {
			t.Errorf("%q = %d,%d,%v", c.in, p, e, err)
		}
	}
	if s := (ServiceEgressAllow{Port: 80, PortEnd: 90}).PortSpec(); s != "80-90" {
		t.Errorf("PortSpec = %q", s)
	}
}
