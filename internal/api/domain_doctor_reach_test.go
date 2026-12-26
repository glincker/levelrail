package api

import (
	"context"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDoctorFactsUseTheTailnetAddressWhenPrivate(t *testing.T) {
	rt, _, db := privateAccessFixture(t, false, tailnetIface)
	rt.domainReach = db
	ctx := context.Background()
	if err := db.SetDomainReachOverride(ctx, "p.example.com", "tailnet"); err != nil {
		t.Fatal(err)
	}
	f := rt.doctorFacts(ctx, &store.DesiredService{Name: "proxied"}, "p.example.com", nil)
	if !slices.Equal(f.ServerIPs, []string{"100.101.2.3"}) || f.ServerHost != "" {
		t.Fatalf("server ips %v host %q", f.ServerIPs, f.ServerHost)
	}
	// A held back domain passes the doctor's own check for any app, so the address needs real ownership.
	f = rt.doctorFacts(ctx, &store.DesiredService{Name: "direct"}, "p.example.com", map[string]bool{"p.example.com": true})
	if slices.Contains(f.ServerIPs, "100.101.2.3") {
		t.Fatalf("a foreign app sees the tailnet address: %v", f.ServerIPs)
	}
}
