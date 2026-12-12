package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

func TestStackSyncOutcome(t *testing.T) {
	cases := []struct {
		name  string
		st    store.StackSyncStatus
		state string
		text  string
	}{
		{"failed", store.StackSyncStatus{LastSHA: "a", Code: "sync_plan_failed"}, pipeline.ReportFailure, "sync_plan_failed"},
		{"pending", store.StackSyncStatus{LastSHA: "a", Pending: true, Counts: map[string]int{"create": 2, "update": 1}}, pipeline.ReportPending, "2 to create, 1 to update, 0 to delete"},
		{"applied", store.StackSyncStatus{LastSHA: "a", AppliedSHA: "a", Revision: 4}, pipeline.ReportSuccess, "revision 4"},
		{"clean", store.StackSyncStatus{LastSHA: "a"}, pipeline.ReportSuccess, "no changes"},
	}
	for _, c := range cases {
		state, desc := stackSyncOutcome(c.st)
		if state != c.state || !strings.Contains(desc, c.text) {
			t.Errorf("%s: got %q %q, want %q containing %q", c.name, state, desc, c.state, c.text)
		}
	}
}
