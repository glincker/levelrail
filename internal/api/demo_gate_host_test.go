package api

import "testing"

// Demo visitors get root reads as plain reads, so host inspection must be closed to them by name.
func TestDemoReadDeniesHostInspection(t *testing.T) {
	for _, p := range []string{
		"/api/v1/migration/adopt/discovery",
		"/api/v1/migration/takeover/plan",
		"/api/v1/migration/takeover/runs/abc",
		"/api/v1/security/host-hardening",
		"/api/v1/system/control-plane-dr/gameday",
		"/api/v1/tracking/connections",
		"/api/v1/tracking/connections/trk_1/projects",
	} {
		if !demoReadDenied(p) {
			t.Errorf("a demo visitor can read %s", p)
		}
	}
}
