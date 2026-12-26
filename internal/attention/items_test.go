package attention

import (
	"strings"
	"testing"
)

func TestCommandForDatabaseSecurityUpdates(t *testing.T) {
	t.Parallel()
	got := commandFor(newItem(Warning, KindDBSecurityUpdates, "databases", ""))
	if !strings.HasSuffix(got, " attention fix "+KindDBSecurityUpdates+":databases") {
		t.Fatalf("command = %q", got)
	}
}
