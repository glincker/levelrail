package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/nodepreflight"
	"github.com/glincker/levelrail/internal/store"
)

func TestNodeInventoryKeepsFactsAfterReportGoesStale(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t)
	reports := agent.NewOnboardingStore()
	rt.SetNodeOnboarding(reports, nodepreflight.ConfigFromEnv(func(string) (string, bool) { return "", false }))
	seedMNNode(t, db, "w1", nil)
	ctx := context.Background()

	facts := nodepreflight.Facts{
		OS: "linux", OSID: "ubuntu", OSVersion: "18.04", OSName: "Ubuntu 18.04", Kernel: "4.15\x00", DiskTotalBytes: 100,
	}
	netBoot := &nodepreflight.NetBoot{
		BootUnixSeconds: 1700000000,
		Interfaces:      []nodepreflight.NetworkInterface{{Name: "eth0", Addresses: []string{"10.0.0.2"}}},
	}
	reports.SetNodeOnboarding("w1", agent.OnboardingReport{Facts: facts, NetBoot: netBoot}, time.Now())
	rt.syncNodeFacts(ctx)
	// An older agent sends neither: the known values stay.
	reports.SetNodeOnboarding("w1", agent.OnboardingReport{Facts: facts}, time.Now())
	rt.syncNodeFacts(ctx)
	reports.SetNodeOnboarding("w1", agent.OnboardingReport{}, time.Now().Add(-time.Hour))
	rt.syncNodeFacts(ctx)

	got, err := rt.nodeInventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %+v", got.Items)
	}
	it := got.Items[0]
	if !it.Reported || it.OSName != "Ubuntu 18.04" || it.Kernel != "4.15" || it.DiskTotalBytes != 100 {
		t.Errorf("item = %+v", it)
	}
	if it.BootUnixSeconds != 1700000000 || interfacesText(it.Interfaces) != "eth0=10.0.0.2" {
		t.Errorf("boot and interfaces = %d %q", it.BootUnixSeconds, interfacesText(it.Interfaces))
	}
	if it.Support != osSupportEnded {
		t.Errorf("support = %q, want %q", it.Support, osSupportEnded)
	}
}

func TestOSSupportStates(t *testing.T) {
	ubuntu := store.NodeFacts{OSID: "ubuntu", OSVersion: "22.04"}
	_, until := osSupport(ubuntu, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), 30)
	eol, err := time.Parse("2006-01-02", until)
	if err != nil {
		t.Fatalf("until = %q: %v", until, err)
	}
	for _, tc := range []struct {
		now  time.Time
		want string
	}{
		{eol.AddDate(0, 0, -90), osSupportOK},
		{eol.AddDate(0, 0, -10), osSupportEnding},
		{eol.AddDate(0, 0, 10), osSupportEnded},
	} {
		if got, _ := osSupport(ubuntu, tc.now, 30); got != tc.want {
			t.Errorf("support at %s = %q, want %q", tc.now.Format("2006-01-02"), got, tc.want)
		}
	}
	if got, _ := osSupport(store.NodeFacts{OSID: "plan9"}, eol, 30); got != osSupportUnknown {
		t.Errorf("unknown distro = %q", got)
	}
}

func TestInventoryCSVNeutralizesFormulas(t *testing.T) {
	var b strings.Builder
	err := writeInventoryCSV(&b, []nodeInventoryItem{{Name: "w1", NodeFacts: store.NodeFacts{OSName: "=HYPERLINK(1)"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "'=HYPERLINK(1)") {
		t.Errorf("csv = %q", b.String())
	}
}
