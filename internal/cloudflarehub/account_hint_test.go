package cloudflarehub

import (
	"strings"
	"testing"
)

func TestAccountUnknownMessageNamesMissingPermission(t *testing.T) {
	t.Parallel()
	got := AccountUnknownMessage(&Check{Features: []Feature{{Feature: FeatureAccount, MissingScope: "x"}, {Feature: FeatureZones, Enabled: true}}})
	if !strings.Contains(got, "Account Settings") || strings.Contains(got, "Zone: Zone: Read") {
		t.Fatalf("message = %q", got)
	}
	if all := AccountUnknownMessage(nil); !strings.Contains(all, "Zone: Zone: Read") {
		t.Fatalf("message = %q", all)
	}
}
