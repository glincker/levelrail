package fixit

import (
	"strings"
	"testing"
)

func TestEnvDualCopyNamesEnvUnsetCommand(t *testing.T) {
	t.Parallel()
	e, ok := Explain("env_dual_copy", "acme-cli")
	if !ok || !strings.Contains(e.Next, "acme-cli env unset <app> <KEY>") {
		t.Fatalf("next = %q, want the env unset command", e.Next)
	}
}
