package backup

import (
	"strings"
	"testing"
)

func TestClassifyBackupFailure(t *testing.T) {
	for errText, want := range map[string]string{
		"upload: api error AccessDenied":               DrillFailureCredentials,
		"write dump: no space left on device":          DrillFailureDisk,
		"dial tcp 10.0.0.1:443: connection refused":    DrillFailureDestination,
		"backup target not found":                      DrillFailureTargetMissing,
		"pg_dump exited with status 1 key=AKIAEXAMPLE": DrillFailureOther,
	} {
		got := ClassifyBackupFailure(errText)
		if got.Kind != want || got.Guidance == "" {
			t.Errorf("ClassifyBackupFailure(%q) = %q %q, want kind %q with guidance", errText, got.Kind, got.Guidance, want)
		}
		if strings.Contains(got.Guidance, "AKIA") || strings.Contains(got.Guidance, "drill") {
			t.Errorf("guidance %q must not echo the error or mention drills", got.Guidance)
		}
	}
}
