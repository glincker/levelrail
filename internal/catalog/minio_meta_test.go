package catalog

import (
	"strings"
	"testing"
)

func TestMinioSaysItNeedsALicenceKey(t *testing.T) {
	m, ok := MetaFor("minio")
	if !ok {
		t.Fatal("minio has no marketplace metadata")
	}
	if m.LicenseClass != "proprietary" || m.Status != StatusDeprecated {
		t.Errorf("license_class = %q, status = %q, want proprietary and deprecated", m.LicenseClass, m.Status)
	}
	for _, text := range []string{m.Description, m.StatusReason} {
		if !strings.Contains(text, "licence key") {
			t.Errorf("%q does not mention the licence key", text)
		}
	}
}
