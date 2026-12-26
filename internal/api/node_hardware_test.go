package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/hwhealth"
	"github.com/glincker/levelrail/internal/nodepreflight"
)

func TestNodeHardwareAttentionAppearsAndClears(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t)
	reports := agent.NewOnboardingStore()
	rt.SetNodeOnboarding(reports, nodepreflight.ConfigFromEnv(func(string) (string, bool) { return "", false }))
	seedMNNode(t, db, "w1", nil)
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/", nil))
	root := []string{AbilityRoot}

	reports.SetNodeOnboarding("w1", agent.OnboardingReport{}, time.Now())
	if got := rt.nodeHardware(req.Context(), "w1"); got.Reported || got.Status != doctorStatusUnknown {
		t.Errorf("old agent = %+v", got)
	}
	reports.SetNodeOnboarding("w1", agent.OnboardingReport{Hardware: &hwhealth.Report{Sources: 1, DegradedArrays: []string{"md2"}}}, time.Now())
	items := rt.nodeHardwareAttentionItems(req, root)
	if len(items) != 1 || items[0].Params["node_id"] != "w1" {
		t.Fatalf("items = %+v", items)
	}
	if got := rt.nodeHardwareAttentionItems(req, []string{AbilityRead}); len(got) != 0 {
		t.Errorf("root only, got %+v", got)
	}
	reports.SetNodeOnboarding("w1", agent.OnboardingReport{Hardware: &hwhealth.Report{Sources: 1}}, time.Now())
	if got := rt.nodeHardwareAttentionItems(req, root); len(got) != 0 {
		t.Errorf("healthy node must clear the item, got %+v", got)
	}
}

func TestNodeHardwareSaysWhenCoverageIsPartial(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t)
	reports := agent.NewOnboardingStore()
	rt.SetNodeOnboarding(reports, nodepreflight.ConfigFromEnv(func(string) (string, bool) { return "", false }))
	seedMNNode(t, db, "w1", nil)
	ctx := httptest.NewRequest(http.MethodGet, "/", nil).Context()
	for _, tc := range []struct {
		name  string
		smart hwhealth.SMART
		want  bool
	}{
		{"no smartctl", hwhealth.SMART{Unavailable: "smartctl is not installed"}, true},
		{"disk not readable", hwhealth.SMART{Disks: []hwhealth.Disk{{Name: "sda", Unavailable: "permission denied"}}}, true},
		{"all disks read", hwhealth.SMART{Disks: []hwhealth.Disk{{Name: "sda"}}}, false},
	} {
		reports.SetNodeOnboarding("w1", agent.OnboardingReport{Hardware: &hwhealth.Report{Sources: 1, SMART: tc.smart}}, time.Now())
		got := rt.nodeHardware(ctx, "w1")
		if got.Status != doctorStatusOK || got.Partial != tc.want || strings.Contains(got.Message, "partial coverage") != tc.want {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}
