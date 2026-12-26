package macosrt

import (
	"errors"
	"strings"
	"testing"
)

func TestLimaFixCarriesVMGate(t *testing.T) {
	r := limaCheck(Deps{
		VMEnvPrefix: "APP_VM_EXPERIMENTAL=on ",
		LookPath:    func(string) (string, error) { return "", errors.New("missing") },
	})
	if !strings.Contains(r.Fix, "with: APP_VM_EXPERIMENTAL=on ") {
		t.Fatalf("fix = %q", r.Fix)
	}
}
