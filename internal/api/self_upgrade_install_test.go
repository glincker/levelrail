package api

import (
	"net/http"
	"testing"
)

func TestSelfUpgradeStatusSaysHowTheServerRuns(t *testing.T) {
	rt, cookie, _ := newSelfUpgradeRouter(t, false, nil)
	status := func() selfUpgradeStatusResource {
		code, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/self-upgrade/status", "")
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, body)
		}
		return decodeBody[selfUpgradeStatusResource](t, body)
	}
	t.Setenv("INVOCATION_ID", "unit")
	rt.selfUpgrade.canLaunch = func() (bool, string) { return false, reasonNotRoot }
	if got := status().Install; got == nil || got.Kind != InstallService || got.Blocker != "not_root" {
		t.Fatalf("host install = %+v", got)
	}

	WithContainerSelfUpgrade(&fakeContainerUpgrader{reason: "no socket"})(rt)
	if got := status().Install; got.Kind != InstallContainer || got.Blocker != "no_socket" {
		t.Fatalf("container install = %+v", got)
	}
	_, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/self-upgrade/plan?target=v1.2.0", "")
	if plan := decodeBody[selfUpgradePlanResource](t, body); plan.CanApply || plan.Command != "docker compose pull && docker compose up -d" {
		t.Fatalf("blocked plan = %+v", plan)
	}
}
