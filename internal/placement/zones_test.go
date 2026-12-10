package placement

import (
	"fmt"
	"testing"
)

func fleetNode(id, zone string, load int) Candidate {
	labels := map[string]string{LabelRegion: "eu", LabelProvider: "hetzner"}
	if zone != "" {
		labels[LabelZone] = zone
	}
	return Candidate{ID: id, Labels: labels, Schedulable: true, Online: true, Load: load}
}

func zoneFleet() []Candidate {
	return []Candidate{
		fleetNode("a1", "a", 0), fleetNode("a2", "a", 0),
		fleetNode("b1", "b", 0), fleetNode("c1", "c", 0),
	}
}

func TestSpreadWithoutZoneLabelsKeepsHeadroomOrder(t *testing.T) {
	cands := []Candidate{
		{ID: "a", Schedulable: true, Online: true, Load: 2},
		{ID: "b", Schedulable: true, Online: true, Load: 0},
	}
	d, err := Spread(cands, Request{Peers: []string{"b"}})
	if err != nil || d.NodeID != "b" {
		t.Fatalf("got %q, %v; want b (no zones, so load decides)", d.NodeID, err)
	}
}

func TestZonesSummary(t *testing.T) {
	got := Zones(zoneFleet())
	if len(got) != 3 || got[0].Zone != "a" || len(got[0].NodeIDs) != 2 || got[0].Region != "eu" {
		t.Fatalf("Zones() = %+v", got)
	}
	if fmt.Sprint(got[0].Providers) != "[hetzner]" {
		t.Fatalf("providers = %v", got[0].Providers)
	}
}
