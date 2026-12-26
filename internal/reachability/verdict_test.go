package reachability

import "testing"

func TestJudge(t *testing.T) {
	port := func(n int, listening bool, external string) PortReport {
		return PortReport{Target: Target{Port: n}, Listening: listening, External: external}
	}
	tests := []struct {
		name    string
		reports []PortReport
		primary string
		want    string
	}{
		{"nothing listens", []PortReport{port(80, false, ExternalNotChecked)}, "203.0.113.7", VerdictNotListening},
		{"outside check passes", []PortReport{port(80, true, ExternalReachable)}, "10.0.0.5", VerdictDirect},
		{"carrier range", []PortReport{port(80, true, ExternalNotChecked)}, "100.64.1.2", VerdictCarrierNAT},
		{"outside check fails", []PortReport{port(80, true, ExternalUnreachable)}, "203.0.113.7", VerdictForwardPorts},
		{"private lan", []PortReport{port(80, true, ExternalNotChecked)}, "192.168.1.10", VerdictForwardPorts},
		{"public unchecked", []PortReport{port(80, true, ExternalNotChecked)}, "203.0.113.7", VerdictNotChecked},
		{"service unsure", []PortReport{port(80, true, ExternalUnknown)}, "", VerdictNotChecked},
	}
	for _, tc := range tests {
		got := Judge(tc.reports, tc.primary)
		if got.Verdict != tc.want || got.Next == "" {
			t.Errorf("%s: got %+v, want %s", tc.name, got, tc.want)
		}
	}
}
