package platformimport

import (
	"strings"
	"testing"
)

func TestPlanNeverDropsAVolumeSilently(t *testing.T) {
	p := BuildPlan(&Discovery{Apps: []App{{SourceID: "a", Name: "shop", Volumes: []Volume{
		{Name: "data", HostPath: "/srv/data", ContainerPath: "/data"},
		{ContainerPath: "/orphan"},
	}}}}, PlanOptions{})
	if len(p.Apps) != 1 || len(p.Apps[0].Volumes) != 1 {
		t.Fatalf("apps = %+v", p.Apps)
	}
	reasons := strings.Join(p.Report.Items[0].Reasons, "\n")
	for _, w := range []string{"host folder /srv/data becomes a named volume", "/orphan) was not imported"} {
		if !strings.Contains(reasons, w) {
			t.Errorf("reasons miss %q: %s", w, reasons)
		}
	}
}
