package supplychain

import "testing"

func TestResolvePolicyInheritance(t *testing.T) {
	warn, enforce := GateWarn, GateBlockOnHigh
	def := DefaultPolicy{Enabled: true, Gate: GateBlockOnCritical}
	tests := []struct {
		name    string
		app     Settings
		project *GateMode
		want    GateMode
		enabled bool
		source  string
	}{
		{"app wins over project", Settings{Explicit: true, Enabled: true, Gate: GateOff}, &enforce, GateOff, true, SourceApp},
		{"project wins over default", Settings{}, &warn, GateWarn, true, SourceProject},
		{"project off turns scanning off", Settings{}, ptrGate(GateOff), GateOff, false, SourceProject},
		{"default when nothing else", Settings{}, nil, GateBlockOnCritical, true, SourceInstance},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolvePolicy(tc.app, tc.project, def)
			if got.Gate != tc.want || got.Enabled != tc.enabled || got.Source != tc.source {
				t.Fatalf("got gate=%q enabled=%v source=%q", got.Gate, got.Enabled, got.Source)
			}
		})
	}
	if g, inherit, err := ParseProjectPolicy("enforce"); err != nil || inherit || g != GateBlockOnHigh {
		t.Fatalf("enforce = %q %v %v", g, inherit, err)
	}
	if _, inherit, err := ParseProjectPolicy("inherit"); err != nil || !inherit {
		t.Fatalf("inherit = %v %v", inherit, err)
	}
	if _, _, err := ParseProjectPolicy("nope"); err == nil {
		t.Fatal("want error for unknown policy")
	}
}

func ptrGate(g GateMode) *GateMode { return &g }
