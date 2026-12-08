package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestDoctorBackupRetention_WarnsOnUnboundedSchedule(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "0", true })
	rt.databases = db
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg1", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseBackupSchedule(ctx, "pg1", "", "0 3 * * *", 0, 0); err != nil {
		t.Fatal(err)
	}
	got := rt.doctorCheckBackupRetention(ctx)
	if got.Status != doctorStatusWarn || !strings.Contains(got.Message, "pg1") || !strings.Contains(got.Fix, "never deletes") {
		t.Fatalf("check = %+v", got)
	}
}
