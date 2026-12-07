package drrunbook

import (
	"strings"
	"testing"
	"time"
)

func TestRenderFillsInstallValuesAndFlagsGaps(t *testing.T) {
	rpo, rto := int64(3600), int64(95)
	out := Render(Input{
		GeneratedAt:  time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC),
		ControlPlane: ControlPlane{Configured: true, InstallID: "inst_1", TargetName: "offsite"},
		Nodes:        []Node{{Name: "n1", Status: "online"}},
		Apps:         []App{{Name: "web", Domains: []string{"example.com"}, Volumes: []string{"data"}}},
		Resources: []Resource{
			{Kind: "database", Name: "orders", State: "verified", RPOSeconds: &rpo, RTOSeconds: &rto, EstimateSeconds: 40},
			{Kind: "volume", App: "web", Name: "data", State: "unprotected"},
		},
	})
	for _, want := range []string{"cp-backups/inst_1/", "example.com", "1h0m0s", "1m35s", "These cannot be restored today: data"} {
		if !strings.Contains(out, want) {
			t.Errorf("runbook misses %q", want)
		}
	}
}
