package failure

import (
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
)

// A stored condition has passed redaction, which must not eat the words the class is recognised by.
func TestClassifyRegistryAuthAfterRedaction(t *testing.T) {
	for _, msg := range []string{
		"unauthorized: authentication required",
		"unauthorized: incorrect username or password",
	} {
		stored := reconcile.RedactConditions([]reconcile.Condition{{Reason: "CreateFailed", Message: msg}})[0]
		got, ok := Classify(Input{Status: "failed", Condition: &Condition{Reason: stored.Reason, Message: stored.Message}}, Options{})
		if !ok || got.Code != CodeRegistryAuthFailed {
			t.Errorf("%q stored as %q: code = %q, want %q", msg, stored.Message, got.Code, CodeRegistryAuthFailed)
		}
	}
}
