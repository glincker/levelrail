package dbadvisor

import (
	"strings"
	"testing"
)

func TestMaintenanceScriptQuotesAndRefuses(t *testing.T) {
	got, err := MaintenanceScript(MaintainVacuumAnalyze, "public", `x"; DROP TABLE y; --`, "tag'1")
	if err != nil || !strings.Contains(got, `"x""; DROP TABLE y; --"`) || !strings.Contains(got, "'tag''1'") {
		t.Fatalf("got %q err %v", got, err)
	}
	if _, err := MaintenanceScript("drop", "public", "t", "a"); err == nil {
		t.Fatal("an unlisted action was built")
	}
	if pct, ok := ParseProgress("50,200\n"); !ok || pct != 25 {
		t.Fatalf("progress = %d %v", pct, ok)
	}
}
