package fixit

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/brand"
)

func TestEnvDualCopyNamesEnvUnsetCommand(t *testing.T) {
	t.Parallel()
	e, ok := Explain("env_dual_copy")
	if !ok || !strings.Contains(e.Next, brand.DefaultClientCommand()+" env unset <app> <KEY>") {
		t.Fatalf("next = %q, want the env unset command", e.Next)
	}
}
