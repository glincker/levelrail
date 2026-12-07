package statuspage

import (
	"strings"
	"testing"
	"time"
)

func TestPageShowsSinceLineAndProblemDays(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	up := 50.0
	v := View{
		Title:       "Acme",
		GeneratedAt: at.Add(2 * time.Hour),
		Components: []ComponentView{{Name: "API", Days: []DayView{
			{Date: "2026-01-01", Status: Operational},
			{Date: "2026-01-02", Status: Outage, Uptime: &up},
		}}},
		Incidents: []IncidentView{{ID: "i1", Title: "Down", Status: StatusInvestigating, StartsAt: at,
			Updates: []UpdateView{{Status: StatusInvestigating, At: at.Add(time.Hour)}}}},
	}
	body, err := RenderHTML(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Since 2026-01-02 03:04 UTC, last update 2026-01-02 04:04 UTC",
		"Days with problems (1)",
		`data-day="2026-01-02: 50.00%`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("page is missing %q", want)
		}
	}
	v.Incidents = nil
	if got := sinceLine(v); got != "Last checked 2026-01-02 05:04 UTC" {
		t.Errorf("sinceLine = %q", got)
	}
}
