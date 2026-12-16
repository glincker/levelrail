package pipeline

import "testing"

func TestCertRenewedHostWildcardIsOneLabel(t *testing.T) {
	if !certHostMatch("*.example.com", "NAS.example.com") || certHostMatch("*.example.com", "a.b.example.com") || certHostMatch("*.example.com", "example.com") {
		t.Fatal("a wildcard must match exactly one label")
	}
}
