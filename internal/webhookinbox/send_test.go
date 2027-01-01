package webhookinbox

import "testing"

func TestTargetURLKeepsHost(t *testing.T) {
	const base = "http://10.0.0.5:3000"
	for _, path := range []string{"", "hooks", "//evil.example/x", "http://evil.example/x", `/\evil.example`, "/%2F/evil.example", "/x\r\nHost: evil", "/x#f"} {
		if got, err := TargetURL(base, path); err == nil {
			t.Errorf("TargetURL(%q) = %q, want refusal", path, got)
		}
	}
	got, err := TargetURL(base, "/hooks/pay?source=a")
	if err != nil || got != base+"/hooks/pay?source=a" {
		t.Errorf("TargetURL = %q, %v", got, err)
	}
}
