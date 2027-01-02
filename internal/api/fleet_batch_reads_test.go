package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type countingSleepStats struct {
	*store.DB
	batch, single int
	fail          bool
}

func (c *countingSleepStats) GetSleepStats(ctx context.Context, name string, now time.Time) (store.SleepStats, error) {
	c.single++
	return c.DB.GetSleepStats(ctx, name, now)
}

func (c *countingSleepStats) GetSleepStatsBatch(ctx context.Context, names []string, now time.Time) (map[string]store.SleepStats, error) {
	c.batch++
	if c.fail {
		return nil, errors.New("boom")
	}
	return c.DB.GetSleepStatsBatch(ctx, names, now)
}

func TestSleepFleetStatsReadInOneBatch(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, name := range []string{"a", "b"} {
		seedApp(t, db, name)
		if err := db.SetAppSleepIdle(ctx, name, 5, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.ListAppSleep(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sleep := &countingSleepStats{DB: db}
	rt.appSleep = sleep
	all := func(string) bool { return true }
	if _, total := rt.fleetSleepStats(ctx, rows, all, time.Now()); total == nil || *total != 0 {
		t.Fatalf("total = %v, want 0", total)
	}
	if sleep.batch != 1 || sleep.single != 0 {
		t.Fatalf("batch = %d, single = %d, want 1 and 0", sleep.batch, sleep.single)
	}
	sleep.fail = true
	if _, total := rt.fleetSleepStats(ctx, rows, all, time.Now()); total != nil {
		t.Fatalf("total = %d, want unknown", *total)
	}
}

func TestWallboardBackupStates(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithWallboard(db))
	ctx := context.Background()
	for name, schedule := range map[string]string{"pg": "0 3 * * *", "new": "0 3 * * *", "off": ""} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE desired_databases SET backup_schedule = ? WHERE name = ?`, schedule, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt_1", Name: "s3", Provider: "aws", Bucket: "backups"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "b1", TargetID: "tgt_1", DatabaseName: "pg", StartedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	board, err := rt.wallboardBoard(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, b := range board.Backups {
		got[b.Name] = b.State
	}
	if want := map[string]string{"pg": store.BackupStatusRunning, "new": "none"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("backups = %v, want %v", got, want)
	}
}

func TestImageAppsRollbackPinsPerService(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, name := range []string{"web", "api"} {
		seedApp(t, db, name)
		if err := db.SaveRollbackPin(ctx, store.RollbackPin{ServiceName: name, DeployAttemptID: "dep_" + name, Image: "img:v1", ImageID: "sha256:" + name, PinRef: "pin/" + name}); err != nil {
			t.Fatal(err)
		}
	}
	rt.deployGate = db
	apps, err := rt.loadImageApps(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 {
		t.Fatalf("apps = %+v", apps)
	}
	for _, a := range apps {
		if len(a.Pins) != 1 || a.Pins[0].DeployID != "dep_"+a.Name || a.Pins[0].PinRef != "pin/"+a.Name {
			t.Errorf("%s pins = %+v", a.Name, a.Pins)
		}
	}
}

func TestImageAppsPinnedDeploysPerService(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, name := range []string{"web", "api"} {
		seedApp(t, db, name)
		a := store.DeployAttempt{ID: "dep_" + name, ServiceName: name, Image: "img:v1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.PinDeploy(ctx, "web", "dep_web", "tester"); err != nil {
		t.Fatal(err)
	}
	apps, err := rt.loadImageApps(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 {
		t.Fatalf("apps = %+v", apps)
	}
	for _, a := range apps {
		if len(a.Attempts) != 1 || a.Attempts[0].Pinned != (a.Name == "web") {
			t.Errorf("%s attempts = %+v", a.Name, a.Attempts)
		}
	}
}

func TestListComposeStacksSameAsPerStackRead(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/one/compose", stackV2, http.StatusOK)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/two/compose", stackV2, http.StatusOK)
	batched := composeDo(t, rt, cookie, http.MethodGet, "/api/v1/compose", "", http.StatusOK)
	rt.appGroups = struct{ AppGroupLister }{rt.appGroups}
	perStack := composeDo(t, rt, cookie, http.MethodGet, "/api/v1/compose", "", http.StatusOK)
	if string(batched) != string(perStack) {
		t.Fatalf("batched = %s\nper stack = %s", batched, perStack)
	}
}
