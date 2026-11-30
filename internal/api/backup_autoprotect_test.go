package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func autoProtectRouter(t *testing.T, on bool, target string) (*Router, *store.DB) {
	t.Helper()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt1", Name: "t", Provider: store.BackupProviderCustom, Endpoint: "https://s3.example.com", Bucket: "b"}); err != nil {
		t.Fatal(err)
	}
	if on {
		if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyBackupAutoProtect, json.RawMessage(`true`), "test"); err != nil {
			t.Fatal(err)
		}
	}
	if target != "" {
		if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyBackupAutoProtectTarget, json.RawMessage(`"`+target+`"`), "test"); err != nil {
			t.Fatal(err)
		}
	}
	return rt, db
}

func TestAutoProtect_DatabaseGetsScheduleOnlyWhenPolicyIsOnWithATarget(t *testing.T) {
	cases := []struct {
		name   string
		on     bool
		target string
		want   bool
	}{
		{"off", false, "tgt1", false},
		{"on without target", true, "", false},
		{"on with unknown target", true, "missing", false},
		{"on with target", true, "tgt1", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rt, db := autoProtectRouter(t, c.on, c.target)
			ctx := context.Background()
			if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
				t.Fatal(err)
			}
			rt.autoProtectDatabase(ctx, "pg", store.EnginePostgres)
			d, err := db.GetDesiredDatabase(ctx, "pg")
			if err != nil {
				t.Fatal(err)
			}
			if got := d.BackupSchedule != ""; got != c.want {
				t.Fatalf("scheduled = %v, want %v (%+v)", got, c.want, d)
			}
			if c.want && (d.BackupTargetID != "tgt1" || d.BackupRetain <= 0 || d.BackupRetainDays <= 0) {
				t.Fatalf("schedule must use the target and bounded retention: %+v", d)
			}
		})
	}
}

func TestAutoProtect_OnlyNewVolumesAndNothingDeleted(t *testing.T) {
	rt, db := autoProtectRouter(t, true, "tgt1")
	ctx := context.Background()
	old := store.DesiredService{Name: "old", Image: "img:v1", Port: 80, Volumes: []store.ServiceVolume{{Name: "app-old-data", ContainerPath: "/d"}}}
	fresh := store.DesiredService{Name: "fresh", Image: "img:v1", Port: 80, Volumes: []store.ServiceVolume{{Name: "app-fresh-data", ContainerPath: "/d"}}}
	for _, s := range []store.DesiredService{old, fresh} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	rt.autoProtectNewVolumes(ctx, []store.DesiredService{old}, []store.DesiredService{old, fresh})
	if cfg, err := db.GetServiceVolumeBackupSchedule(ctx, "fresh", "data"); err != nil || cfg.BackupTargetID != "tgt1" || cfg.BackupSchedule == "" {
		t.Fatalf("new volume not protected: %+v, %v", cfg, err)
	}
	if _, err := db.GetServiceVolumeBackupSchedule(ctx, "old", "data"); err == nil {
		t.Fatal("an existing service's volume was scheduled")
	}
}
