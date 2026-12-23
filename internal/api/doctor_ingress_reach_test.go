package api

import "testing"

func TestIngressReachResult(t *testing.T) {
	tests := []struct {
		name        string
		inContainer bool
		ifaces      []string
		want        string
	}{
		{"binary on the host", false, []string{"lo", "eth0"}, ""},
		{"bridge container", true, []string{"lo", "eth0", "tunl0"}, doctorStatusFail},
		{"host network container", true, []string{"lo", "bond0", "docker0"}, doctorStatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ingressReachResult(tc.inContainer, tc.ifaces)
			status := ""
			if len(got) == 1 {
				status = got[0].Status
			}
			if status != tc.want {
				t.Fatalf("status = %q, want %q", status, tc.want)
			}
		})
	}
}
