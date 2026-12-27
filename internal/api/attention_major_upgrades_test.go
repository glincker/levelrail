package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func TestMajorUpgradeItem(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, status, err, state, severity string
	}{
		{"failed", store.BackupStatusFailed, "raw driver output", "failed", attention.Warning},
		{"rollback refused", store.BackupStatusSucceeded, "rollback refused", "rollback_refused", attention.Warning},
		{"unsettled", store.BackupStatusRunning, "the database stays stopped", "stopped", attention.Critical},
		{"in progress", store.BackupStatusRunning, "", "", ""},
		{"succeeded", store.BackupStatusSucceeded, "", "", ""},
		{"rolled back", store.MajorUpgradeStatusRolledBack, "rolled back to version 16", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			it, ok := majorUpgradeItem(store.MajorUpgrade{DatabaseName: "main", Status: c.status, Error: c.err})
			if ok != (c.state != "") {
				t.Fatalf("ok = %v, item = %+v", ok, it)
			}
			if ok && (it.Params["state"] != c.state || it.Severity != c.severity || it.Detail == c.err || it.Link != upgradesLink("main")) {
				t.Fatalf("item = %+v, want state %s severity %s", it, c.state, c.severity)
			}
		})
	}
}
