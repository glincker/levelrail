package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func seedReleased(t *testing.T, db *DB) (*DesiredService, ReleasedRecord) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Env: map[string]string{"A": "1"}}); err != nil {
		t.Fatal(err)
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	rec := ReleasedRecord{ServiceName: "web", Release: "web-1", ReleaseKey: svc.ReleaseKey(), RestartNonce: svc.RestartNonce,
		Image: svc.Image, Port: 80, Volumes: []string{"app-web-data"}, Sealed: []byte("sealed")}
	confirmRelease(t, db, rec)
	return svc, rec
}

func confirmRelease(t *testing.T, db *DB, rec ReleasedRecord) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveReleasedCandidate(ctx, AppliedConfig{ServiceName: "web", Release: rec.Release}, rec); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.PromoteReleased(ctx, "web", rec.Release, time.Now()); err != nil || !ok {
		t.Fatalf("promote = %v, %v", ok, err)
	}
}

func matchingRelease(t *testing.T, db *DB) bool {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := db.GetReleasedRecord(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return rec != nil && rec.Matches(*svc)
}

func TestReleasedCopyFollowsHeldRestartOnly(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	_, late := seedReleased(t, db)
	if err := db.MarkServicesEnvDirty(ctx, []string{"web"}); err != nil {
		t.Fatal(err)
	}

	if held, err := db.RestartServiceHeld(ctx, "web", false); err != nil || !held || !matchingRelease(t, db) {
		t.Fatalf("held restart = %v, %v, copy matches = %v", held, err, matchingRelease(t, db))
	}
	if err := db.UpdateServiceSuspended(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || !svc.EnvDirty {
		t.Errorf("env latch lost by a held start: %v", err)
	}

	if err := db.RestartService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if matchingRelease(t, db) {
		t.Error("the copy still matches after a release")
	}
	if held, err := db.RestartServiceHeld(ctx, "web", false); err != nil || held {
		t.Errorf("held restart without a matching copy = %v, %v", held, err)
	}
	// A confirmation of the first release that arrives now must not become the copy of the second.
	late.Sealed = []byte("late")
	confirmRelease(t, db, late)
	if rec, err := db.GetReleasedRecord(ctx, "web"); err != nil || string(rec.Sealed) == "late" {
		t.Errorf("late confirmation replaced the copy: %v", err)
	}
}

func TestReleasedPortsAndGuardedReplace(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	svc, _ := seedReleased(t, db)
	svc.Port = 9090
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	if ports, err := db.ReleasedPorts(ctx); err != nil || len(ports) != 1 || ports[0].Port != 80 || !ports[0].Matches(*svc) {
		t.Errorf("released ports = %v, %v, want 80", ports, err)
	}
	if err := db.SupersedeReleased(ctx, "web", svc.RestartNonce); err != nil {
		t.Fatal(err)
	}
	if ports, err := db.ReleasedPorts(ctx); err != nil || len(ports) != 0 {
		t.Errorf("ports of a retired copy = %v, %v, want none", ports, err)
	}
	if vols, err := db.ReleasedVolumes(ctx); err != nil || len(vols["web"]) != 1 {
		t.Errorf("released volumes = %v, %v", vols, err)
	}
	if err := db.ReplaceReleasedSealed(ctx, "web", []byte("stale"), []byte("x")); !errors.Is(err, ErrReleasedSettingsChanged) {
		t.Errorf("replace from a stale read = %v", err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if rec, err := db.GetReleasedRecord(ctx, "web"); err != nil || rec != nil {
		t.Errorf("copy left after the app is gone: %v, %v", rec, err)
	}
}

func TestDeployOrderKeepsCopyOfRunningApp(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		db := openTestDB(t)
		ctx := context.Background()
		svc, _ := seedReleased(t, db)
		if err := db.UpdateServiceSuspended(ctx, "web", stopped); err != nil {
			t.Fatal(err)
		}
		next := *svc
		// A deploy of another image that never goes live, then a rollback to the first.
		for _, image := range []string{"img:2", "img:1"} {
			next.Image = image
			if err := db.SaveDesiredServiceOrdered(ctx, next, DeployOrder{}, nil); err != nil {
				t.Fatal(err)
			}
		}
		if got := matchingRelease(t, db); got == stopped {
			t.Errorf("stopped = %v: copy matches = %v", stopped, got)
		}
	}
}

func TestDamagedVolumeListKeepsEveryVolumeOfItsAppOnly(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedReleased(t, db)
	if _, err := db.ExecContext(ctx, `INSERT INTO released_settings (state, service_name, release, release_key, restart_nonce, image, port, volumes, env_hashes, fields, settings_hash, sealed, superseded, released_at)
		SELECT state, 'api', release, release_key, restart_nonce, image, port, '["app-api-data"]', env_hashes, fields, settings_hash, sealed, superseded, released_at FROM released_settings`); err != nil {
		t.Fatal(err)
	}
	for _, damaged := range []string{`["app-web`, `{}`, `null`, ``} {
		if _, err := db.ExecContext(ctx, `UPDATE released_settings SET volumes = ? WHERE service_name = 'web'`, damaged); err != nil {
			t.Fatal(err)
		}
		vols, err := db.ReleasedVolumes(ctx)
		if err != nil {
			t.Fatalf("%q: %v", damaged, err)
		}
		kept := map[string]bool{}
		for _, names := range vols {
			for _, v := range names {
				kept[v] = true
			}
		}
		for name, want := range map[string]bool{"app-web-data": true, "app-web-old": true, "app-api-data": true, "app-api-old": false} {
			if VolumeListed(kept, name) != want {
				t.Errorf("%q: %s kept = %v, want %v", damaged, name, !want, want)
			}
		}
		if rec, err := db.GetReleasedRecord(ctx, "web"); err != nil || rec == nil {
			t.Errorf("%q: copy = %v, %v, want it still usable", damaged, rec, err)
		}
	}
}

func TestDamagedVolumeListCoversSharedComposeVolumes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedReleased(t, db)
	if err := db.SaveApp(ctx, App{ID: "shop", Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	// web stands in for a compose service that mounts a volume owned by the db service of its app.
	for _, q := range []string{`UPDATE desired_services SET app_id = 'shop' WHERE name = 'web'`, `UPDATE released_settings SET volumes = 'damaged' WHERE service_name = 'web'`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	vols, err := db.ReleasedVolumes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]bool{}
	for _, v := range vols["web"] {
		kept[v] = true
	}
	for name, want := range map[string]bool{"app-web-data": true, "app-shop-db-data": true, "app-other-data": false} {
		if VolumeListed(kept, name) != want {
			t.Errorf("%s kept = %v, want %v", name, !want, want)
		}
	}
}
