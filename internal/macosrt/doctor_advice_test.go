package macosrt

import (
	"strings"
	"testing"
)

func TestAdviceFitsWhetherAVMExists(t *testing.T) {
	for _, exists := range []bool{false, true} {
		d := Deps{VMExists: exists, PortFree: func(int) bool { return false }}
		fix := portCheck(d, 8080).Fix
		if strings.Contains(fix, "vm init") == exists || strings.Contains(fix, "vm set") != exists {
			t.Errorf("exists=%t: %s", exists, fix)
		}
	}
	intel := archCheck(Deps{GOARCH: "amd64", Sysctl: func(string) (string, error) { return "0", nil }})
	if !strings.Contains(intel.Fix, " dev`") || !strings.Contains(intel.Fix, "remote server") {
		t.Errorf("intel: %s", intel.Fix)
	}
}
