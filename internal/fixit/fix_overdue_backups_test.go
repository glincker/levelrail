package fixit

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func overdueDeps(run map[string]error) OverdueBackupsDeps {
	return OverdueBackupsDeps{
		List: func(context.Context) ([]OverdueBackup, error) {
			return []OverdueBackup{{Name: "pg"}, {Name: "web", Volume: "data"}}, nil
		},
		Run: func(_ context.Context, b OverdueBackup) error { return run[b.Name] },
	}
}

func TestOverdueBackupsFixNamesOnlyVisibleItems(t *testing.T) {
	t.Parallel()
	d := overdueDeps(nil)
	a, err := OverdueBackupsFix(d).Detect(context.Background())
	if err != nil || !a.Failing || a.Targets != 2 || len(a.Changes) != 0 || strings.Contains(a.Detail, "web") {
		t.Fatalf("no viewer: %+v %v", a, err)
	}
	d.Visible = func(context.Context) func(OverdueBackup) bool {
		return func(b OverdueBackup) bool { return b.Volume == "" }
	}
	a, err = OverdueBackupsFix(d).Detect(context.Background())
	if err != nil || a.Targets != 1 || len(a.Changes) != 1 || a.Changes[0].Label != "Back up database pg" {
		t.Fatalf("limited viewer: %+v %v", a, err)
	}
}

func TestOverdueBackupsFixListsEachResult(t *testing.T) {
	t.Parallel()
	err := OverdueBackupsFix(overdueDeps(map[string]error{"web": errors.New("boom")})).Run(context.Background(), Input{})
	if err == nil || err.Error() != "database pg: backed up; volume web/data: failed: boom" {
		t.Fatalf("failure: %v", err)
	}
	err = OverdueBackupsFix(overdueDeps(map[string]error{"pg": ErrBackupRunning})).Run(context.Background(), Input{})
	if !errors.Is(err, ErrNotReady) || !strings.Contains(err.Error(), "volume web/data: backed up") {
		t.Fatalf("running: %v", err)
	}
}
