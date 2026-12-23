package plugin

import (
	"slices"
	"strings"
	"testing"
)

func capMan() Manifest {
	return Manifest{Readiness: ReadinessBlock{Capabilities: []CapabilityDecl{
		{ID: CapObjectStorage, Needs: []string{"oss:PutObject"}, UnlockedBy: []string{"AliyunOSSFullAccess"}},
		{ID: CapServersCreateDelete, Needs: []string{"ecs:RunInstances", "ecs:DeleteInstance"}, UnlockedBy: []string{"AliyunECSFullAccess"}, Checks: []string{"probe_run", "probe_delete"}},
		{ID: CapBillingRead, Needs: []string{"bss:QueryAccountBalance"}, UnlockedBy: []string{"AliyunBSSReadOnlyAccess"}, Checks: []string{"probe_billing"}},
	}}}
}

func states(t *testing.T, got []Capability) map[string]string {
	t.Helper()
	if len(got) != len(CapabilityIDs) {
		t.Fatalf("matrix has %d rows, want %d", len(got), len(CapabilityIDs))
	}
	out := map[string]string{}
	for i, c := range got {
		if c.ID != CapabilityIDs[i] {
			t.Fatalf("row %d is %s, want %s (fixed order)", i, c.ID, CapabilityIDs[i])
		}
		out[c.ID] = c.State
	}
	return out
}

func TestCapabilityMatrixStates(t *testing.T) {
	ck := func(pairs ...string) []ReadinessCheck {
		var out []ReadinessCheck
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, ReadinessCheck{ID: pairs[i], State: pairs[i+1]})
		}
		return out
	}
	cases := []struct {
		name   string
		checks []ReadinessCheck
		create string
		billOK string
	}{
		{"all enabled", ck("probe_run", ReadinessOK, "probe_delete", ReadinessOK, "probe_billing", ReadinessOK), CapEnabled, CapEnabled},
		{"partial", ck("probe_run", ReadinessOK, "probe_delete", ReadinessBlocked, "probe_billing", ReadinessOK), CapPartial, CapEnabled},
		{"all denied", ck("probe_run", ReadinessBlocked, "probe_delete", ReadinessBlocked, "probe_billing", ReadinessBlocked), CapOff, CapOff},
		{"timeout leaves checks unknown", ck("probe_run", ReadinessUnknown, "probe_delete", ReadinessUnknown, "probe_billing", ReadinessUnknown), CapUnknown, CapUnknown},
		{"one passed one timed out is partial", ck("probe_run", ReadinessOK, "probe_delete", ReadinessUnknown), CapPartial, CapUnknown},
		{"no probes reported", nil, CapUnknown, CapUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildCapabilityMatrix(capMan(), tc.checks)
			st := states(t, got)
			if st[CapServersCreateDelete] != tc.create || st[CapBillingRead] != tc.billOK {
				t.Fatalf("states = %v", st)
			}
			if st[CapObjectStorage] != CapUnknown || st[CapRemoteSetup] != CapUnknown {
				t.Fatalf("a capability without probes must be unknown, got %v", st)
			}
		})
	}
}

func TestCapabilityMatrixNeedsUnlockedByAndMasking(t *testing.T) {
	man := capMan()
	man.Readiness.Capabilities[1].UnlockedBy = []string{"Policy1234567890123456"}
	got := BuildCapabilityMatrix(man, []ReadinessCheck{{ID: "probe_run", State: ReadinessOK}, {ID: "probe_delete", State: ReadinessBlocked}})
	row := got[0]
	if !slices.Equal(row.Needs, []string{"ecs:RunInstances", "ecs:DeleteInstance"}) {
		t.Fatalf("needs = %v", row.Needs)
	}
	if strings.Contains(strings.Join(row.UnlockedBy, ","), "1234567890") || row.UnlockedBy[0] != "Policy****" {
		t.Fatalf("an account id must be masked: %v", row.UnlockedBy)
	}
	if row.LabelKey != "cloud.capability.servers_create_delete" {
		t.Fatalf("label key = %s", row.LabelKey)
	}
	all := BuildCapabilityMatrix(capMan(), []ReadinessCheck{{ID: "probe_run", State: ReadinessOK}, {ID: "probe_delete", State: ReadinessOK}})
	if len(all[0].UnlockedBy) != 0 || all[0].UnlockedBy == nil {
		t.Fatalf("an enabled capability lists nothing to unlock, as an empty array: %#v", all[0].UnlockedBy)
	}
}

func TestVisibleChecksHideProbes(t *testing.T) {
	got := VisibleChecks([]ReadinessCheck{{ID: "network"}, {ID: "probe_run"}, {ID: "quota"}})
	if len(got) != 2 || got[0].ID != "network" || got[1].ID != "quota" {
		t.Fatalf("visible = %+v", got)
	}
}

func TestManifestDisplayNameAndCapabilityRules(t *testing.T) {
	good := string(cloudManifest("display_name: Fake cloud again\n"))
	good = strings.Replace(good, "display_name: Fake cloud\n", "", 1)
	if _, err := ParseManifest([]byte(good)); err != nil {
		t.Fatalf("a short printable display_name must parse: %v", err)
	}
	cases := []struct{ name, extra string }{
		{"too long", "display_name: " + strings.Repeat("a", 41) + "\n"},
		{"unknown capability", "readiness:\n  capabilities:\n    - { id: mine_bitcoin }\n"},
		{"account id in a permission", "readiness:\n  capabilities:\n    - { id: billing_read, needs: [\"bss:Query12345678\"] }\n"},
		{"bad check id", "readiness:\n  capabilities:\n    - { id: billing_read, checks: [\"Bad Id\"] }\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(string(cloudManifest(tc.extra)), "display_name: Fake cloud\n", "", 1)
			if _, err := ParseManifest([]byte(raw)); err == nil {
				t.Fatal("manifest must be refused")
			}
		})
	}
}
