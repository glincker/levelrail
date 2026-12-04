package proxyguard

import (
	"testing"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestRestrictiveKindsMatchTrafficPolicy(t *testing.T) {
	want := []string{trafficpolicy.KindGeo, trafficpolicy.KindShield, trafficpolicy.KindForwarders}
	if len(restrictiveKinds) != len(want) {
		t.Fatalf("restrictiveKinds = %v, want %v", restrictiveKinds, want)
	}
	for _, k := range want {
		if !restrictiveKinds[k] {
			t.Errorf("restrictiveKinds is missing %q", k)
		}
	}
}
