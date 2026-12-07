package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/usagecost"
)

func TestCostMonthlyGroupsPerProjectAndDefaultsMonth(t *testing.T) {
	res := []usagecost.Group{
		{Kind: usagecost.KindApp, Name: "web", ProjectID: "p1", Total: 3, Compute: 3},
		{Kind: usagecost.KindDatabase, Name: "db", ProjectID: "p1", Total: 5, Storage: 5},
		{Kind: usagecost.KindApp, Name: "solo", Total: 1},
		{Kind: usagecost.KindIdle, Name: "idle", Total: 9},
	}
	out := buildCostMonthly("2026-11", "USD", res, map[string]string{"project:p1": "shop"})
	if out.Total != 9 || len(out.Projects) != 2 || out.Projects[0].Project != "shop" || out.Projects[0].Apps[0].Name != "db" {
		t.Fatalf("report = %+v", out)
	}
	if out.Projects[1].Project != "unassigned" {
		t.Fatalf("unassigned = %+v", out.Projects[1])
	}
	p, m, err := parseCostMonth("", time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	if err != nil || m != "2026-11" || p.To.Format("2006-01-02") != "2026-12-01" {
		t.Fatalf("default month = %v %s %v", p, m, err)
	}
	if _, _, err := parseCostMonth("2027-01", time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("future month accepted")
	}
}
