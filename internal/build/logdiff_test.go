package build

import "testing"

func TestDiffLogsIgnoresNoise(t *testing.T) {
	good := []string{"#3 1.2 2026-01-01T10:00:00Z resolve sha256:aaaaaaaaaaaaaaaaaaaaaaaa", "done in 4.1s"}
	bad := []string{"done in 9s", "#7 8.8 2026-02-02T11:00:00Z resolve sha256:bbbbbbbbbbbbbbbbbbbbbbbb"}
	if d := DiffLogs(good, bad); !d.Identical {
		t.Fatalf("expected identical, got %+v", d)
	}
}

func TestDiffLogsFindsDivergenceAndPackages(t *testing.T) {
	good := []string{"npm ci\nadded left-pad@1.3.0", "compiled"}
	bad := []string{"npm ci\nadded left-pad@2.0.0", "warning: thing is deprecated", "error: boom"}
	d := DiffLogs(good, bad)
	if d.FirstDivergence == nil || d.FirstDivergence.Line != 2 {
		t.Fatalf("divergence = %+v", d.FirstDivergence)
	}
	if len(d.NewWarnings) != 1 || len(d.NewErrors) != 1 {
		t.Fatalf("warnings %v errors %v", d.NewWarnings, d.NewErrors)
	}
	if len(d.ChangedPackages) != 1 || d.ChangedPackages[0].Before != "1.3.0" || d.ChangedPackages[0].After != "2.0.0" {
		t.Fatalf("packages = %+v", d.ChangedPackages)
	}
}
