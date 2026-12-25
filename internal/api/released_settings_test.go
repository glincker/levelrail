package api

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func webService(t *testing.T, db *store.DB) store.DesiredService {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return *svc
}

// keepReleased stores the copy web's last release left: A=1 and TOKEN=old-token.
func keepReleased(t *testing.T, rt *Router, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	svc := webService(t, db)
	applied, err := db.GetAppliedConfig(ctx, "web")
	if err != nil || applied == nil {
		t.Fatalf("no applied config: %v", err)
	}
	s := store.ReleasedSettingsOf(svc)
	s.Env = map[string]string{"A": "1"}
	s.SecretEnv = []store.SecretEnvRef{{Name: "TOKEN"}}
	s.Secrets = map[string]string{"TOKEN": "old-token"}
	rec := store.ReleasedRecord{ServiceName: "web", Release: applied.Release, ReleaseKey: svc.ReleaseKey(), RestartNonce: svc.RestartNonce,
		Image: svc.Image, Port: svc.Port, Volumes: s.VolumeNames()}
	if err := rt.secrets.(releasedSealer).SealReleased(ctx, "web", s, func(sealed []byte) error {
		rec.Sealed = sealed
		return db.SaveReleasedCandidate(ctx, *applied, rec)
	}); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.PromoteReleased(ctx, "web", applied.Release, applied.AppliedAt); err != nil || !ok {
		t.Fatalf("promote = %v, %v", ok, err)
	}
}

func releasedOf(t *testing.T, rt *Router, db *store.DB) store.ReleasedSettings {
	t.Helper()
	ctx := context.Background()
	rec, err := rt.matchingCopy(ctx, webService(t, db))
	if err != nil || rec == nil {
		t.Fatalf("no copy: %v", err)
	}
	s, err := rt.openReleased(ctx, rec)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func copyMatches(t *testing.T, rt *Router, db *store.DB) bool {
	t.Helper()
	rec, err := rt.matchingCopy(context.Background(), webService(t, db))
	if err != nil {
		t.Fatal(err)
	}
	return rec != nil
}

func TestStartUsesReleasedSettingsByDefault(t *testing.T) {
	for _, asRoot := range []bool{false, true} {
		rt, db, cookie, member := newStoppedEnvRouter(t, true, true)
		keepReleased(t, rt, db)
		if !asRoot {
			cookie = member
		}
		p := pending(t, rt, cookie)
		if p.Released == nil || !p.Released.Stopped || !p.Released.Readable || p.Released.Waiting != 1 ||
			p.Released.CanRelease != asRoot || (p.Released.Plan != "") != asRoot {
			t.Fatalf("root %v: released status = %+v", asRoot, p.Released)
		}
		if keys := p.Released.Changes[0].Keys; len(keys) != 1 || keys[0] != "A" {
			t.Errorf("changed keys = %v, want only A", keys)
		}
		var got releasedStartResource
		if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/start", "", &got); code != http.StatusOK {
			t.Fatalf("root %v: start = %d", asRoot, code)
		}
		if !got.StartedOnRelease || got.SavedChangesWaiting != 1 || got.ReleasedSavedChanges || startReleaseAudits(t, db) != 0 {
			t.Errorf("root %v: start = %+v", asRoot, got)
		}
		if startTestStopped(t, db) || !copyMatches(t, rt, db) {
			t.Errorf("root %v: the start left the released settings", asRoot)
		}
	}
}

func TestReleaseAndStartNeedsRootAndTheShownPlan(t *testing.T) {
	rt, db, root, member := newStoppedEnvRouter(t, true, true)
	keepReleased(t, rt, db)
	start := func(cookie *http.Cookie, plan string) (int, string) {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/start?release_changes="+url.QueryEscape(plan), ""))
		return rec.Code, rec.Body.String()
	}
	shown := pending(t, rt, root).Released.Plan
	if code, body := start(member, shown); code != http.StatusConflict || !strings.Contains(body, "administrator") {
		t.Fatalf("member release = %d %s", code, body)
	}
	saveWeb(t, db, func(svc *store.DesiredService) { svc.Env = map[string]string{"A": "3"} })
	if code, body := start(root, shown); code != http.StatusConflict || !strings.Contains(body, "look at them again") {
		t.Fatalf("release of a stale plan = %d %s", code, body)
	}
	if !startTestStopped(t, db) || !copyMatches(t, rt, db) {
		t.Fatal("a refused release changed the app")
	}
	if code, body := start(root, pending(t, rt, root).Released.Plan); code != http.StatusOK || !strings.Contains(body, `"released_saved_changes":true`) {
		t.Fatalf("release = %d %s", code, body)
	}
	if startTestStopped(t, db) || copyMatches(t, rt, db) || startReleaseAudits(t, db) != 1 {
		t.Errorf("stopped = %v, copy matches = %v, %d audits", startTestStopped(t, db), copyMatches(t, rt, db), startReleaseAudits(t, db))
	}
}

func TestUnreadableReleasedSettingsRefuseStart(t *testing.T) {
	rt, db, root, member := newStoppedEnvRouter(t, true, true)
	keepReleased(t, rt, db)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.secrets = secrets.NewManager(db, mk)
	for _, cookie := range []*http.Cookie{member, root} {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/start", ""))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "cannot be read") {
			t.Errorf("start = %d %s", rec.Code, rec.Body.String())
		}
	}
	if !startTestStopped(t, db) {
		t.Error("the app was started")
	}
	if hold, err := rt.SavedChangesHold(context.Background(), "web"); err != nil || hold != msgReleasedUnreadable {
		t.Errorf("wake hold = %q, %v", hold, err)
	}
}

func TestRotationReplacesReleasedSecret(t *testing.T) {
	rt, db, _, _ := newStoppedEnvRouter(t, true, true)
	keepReleased(t, rt, db)
	ctx := context.Background()
	b := rotationBackend{rt: rt}
	set := func(key, value string) {
		if err := rt.secrets.(*secrets.Manager).SetValue(ctx, "web", key, value); err != nil {
			t.Fatal(err)
		}
	}
	released := func() map[string]string { return releasedOf(t, rt, db).Secrets }
	set("TOKEN", "new-token")
	// The value the rotation replaced was an edit nobody released, so the app never ran with it.
	set("TOKEN_PREVIOUS", "unreleased")
	for _, key := range []string{"TOKEN", "LATER"} {
		if err := b.ApplyRotated(ctx, "web", "web", key, "new-token", true); err != nil {
			t.Fatal(err)
		}
	}
	if got := released(); got["TOKEN"] != "new-token" || got["TOKEN_PREVIOUS"] != "old-token" || len(got) != 2 {
		t.Fatalf("released secrets hold keys %d, want the rotated pair only", len(got))
	}
	if err := b.DeleteValue(ctx, "web", "TOKEN_PREVIOUS"); err != nil {
		t.Fatal(err)
	}
	if got := released(); got["TOKEN"] != "new-token" || len(got) != 1 {
		t.Error("the expired previous value is still in the copy")
	}
	if err := b.Restart(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if !copyMatches(t, rt, db) {
		t.Error("the restart after a rotation released the saved changes")
	}
}

func TestSystemEnvEditKeepsOtherChangesPending(t *testing.T) {
	rt, db, _, _ := newStoppedEnvRouter(t, true, true)
	keepReleased(t, rt, db)
	ctx := context.Background()
	if err := rt.restartWithEnv(ctx, "web", false, map[string]string{"A": "2"}, map[string]string{"A": "9", "HOST": "db"}, nil); err != nil {
		t.Fatal(err)
	}
	s := releasedOf(t, rt, db)
	if s.Env["A"] != "1" || s.Env["HOST"] != "db" {
		t.Errorf("released env = %v, want A kept and HOST added", s.Env)
	}
}

func TestDataKeyRotationKeepsReleasedCopyReadable(t *testing.T) {
	rt, db, _, _ := newStoppedEnvRouter(t, true, true)
	keepReleased(t, rt, db)
	ctx := context.Background()
	before, err := db.GetReleasedRecord(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := secrets.NewDEKRotator(rt.secrets.(*secrets.Manager), db, nil).RotateOne(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	after, err := db.GetReleasedRecord(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if string(before.Sealed) == string(after.Sealed) {
		t.Error("the copy was not re-encrypted")
	}
	if !rt.releasedReadable(ctx, after) {
		t.Error("the copy does not follow the new data key")
	}
	if _, err := rt.secrets.(releasedSealer).OpenReleased(ctx, "web", func() ([]byte, error) { return before.Sealed, nil }); err == nil {
		t.Error("the copy sealed under the old data key still opens")
	}
}

func TestUnreadableCopyDoesNotBlockDataKeyRotation(t *testing.T) {
	rt, db, root, _ := newStoppedEnvRouter(t, true, true)
	keepReleased(t, rt, db)
	ctx := context.Background()
	rec, err := db.GetReleasedRecord(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceReleasedSealed(ctx, "web", rec.Sealed, []byte("broken")); err != nil {
		t.Fatal(err)
	}
	if _, err := secrets.NewDEKRotator(rt.secrets.(*secrets.Manager), db, nil).RotateOne(ctx, "web"); err != nil {
		t.Fatalf("rotation = %v, want it to go on without the copy", err)
	}
	if code := serve(rt, authedRequest(t, root, http.MethodPost, "/api/v1/apps/web/start", "")).Code; code != http.StatusConflict || !startTestStopped(t, db) {
		t.Errorf("start after the copy was dropped = %d, want it refused", code)
	}
}

func TestRestartOfStoppedAppReleasesNothing(t *testing.T) {
	for name, restart := range map[string]func(t *testing.T, rt *Router, root *http.Cookie){
		"project restart": func(t *testing.T, rt *Router, root *http.Cookie) {
			if rec := serve(rt, authedRequest(t, root, http.MethodPost, "/api/v1/projects/proj_1/restart", "")); rec.Code/100 != 2 {
				t.Fatalf("project restart = %d %s", rec.Code, rec.Body.String())
			}
		},
		// What compose redeploy and the bulk restart call for each member.
		"member restart": func(t *testing.T, rt *Router, _ *http.Cookie) {
			if err := rt.restartRequested(context.Background(), "web", true); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, root, _ := newStoppedEnvRouter(t, true, true)
			keepReleased(t, rt, db)
			before := webService(t, db).RestartNonce
			restart(t, rt, root)
			if webService(t, db).RestartNonce == before {
				t.Fatal("the app was not restarted")
			}
			// A volume restore resumes the app without any approval check.
			if err := rt.resumeStoppedApp(context.Background(), "web"); err != nil {
				t.Fatal(err)
			}
			if startTestStopped(t, db) || releasedOf(t, rt, db).Env["A"] != "1" {
				t.Error("the resumed app does not run on its released settings")
			}
		})
	}
}

func TestRedeployWithoutChangesKeepsCopy(t *testing.T) {
	for _, tc := range []struct {
		name           string
		stopped, dirty bool
		want           bool
	}{
		{"running and healthy", false, false, true},
		{"stopped with nothing waiting", true, false, true},
		{"stopped with a change that was approved", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _ := newEnvRestartRouter(t, true, tc.dirty)
			keepReleased(t, rt, db)
			ctx := context.Background()
			if err := db.UpdateServiceSuspended(ctx, "web", tc.stopped); err != nil {
				t.Fatal(err)
			}
			svc := webService(t, db)
			if _, err := rt.executeConfirmedDeploy(ctx, svc, svc.Image, confirmedDeployOptions{reason: "test"}); err != nil {
				t.Fatal(err)
			}
			saveWeb(t, db, func(svc *store.DesiredService) { svc.Env = map[string]string{"A": "9"} })
			if got := copyMatches(t, rt, db); got != tc.want {
				t.Errorf("copy still in use = %v, want %v", got, tc.want)
			}
			if webService(t, db).Suspended != tc.stopped {
				t.Error("the deploy changed whether the app runs")
			}
		})
	}
}

func TestMemberRotationWaitsForRelease(t *testing.T) {
	rt, db, _, _ := newStoppedEnvRouter(t, true, true)
	rt.SetSecretRotation(db, 5, 0)
	keepReleased(t, rt, db)
	ctx := context.Background()
	if err := rt.secrets.(*secrets.Manager).SetValue(ctx, "web", "TOKEN", "old-token"); err != nil {
		t.Fatal(err)
	}
	u := storeUserWithAbilitiesForTest(t, db, "rotator@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy})
	rec := serve(rt, authedRequest(t, sessionCookieForTest(t, rt, u.ID), http.MethodPost, "/api/v1/apps/web/secrets/TOKEN/rotate", `{"value":"member-value"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate = %d %s", rec.Code, rec.Body.String())
	}
	want := map[string]string{"TOKEN": "old-token"}
	if got := releasedOf(t, rt, db).Secrets; !maps.Equal(got, want) {
		t.Fatal("a member's rotation reached the released settings")
	}
	if err := (rotationBackend{rt: rt}).DeleteValue(ctx, "web", "TOKEN_PREVIOUS"); err != nil {
		t.Fatal(err)
	}
	if got := releasedOf(t, rt, db).Secrets; !maps.Equal(got, want) {
		t.Error("the end of the grace period released the waiting value")
	}
}

func TestSystemEnvEditRestoresEnvLatch(t *testing.T) {
	for _, before := range []bool{false, true} {
		rt, db, _ := newEnvRestartRouter(t, true, false)
		keepReleased(t, rt, db)
		ctx := context.Background()
		if err := db.MarkServicesEnvDirty(ctx, []string{"web"}); err != nil {
			t.Fatal(err)
		}
		if err := rt.restartWithEnv(ctx, "web", before, nil, map[string]string{"HOST": "db"}, nil); err != nil {
			t.Fatal(err)
		}
		if got := webService(t, db).EnvDirty; got != before {
			t.Errorf("env latch = %v, want %v as before the edit", got, before)
		}
	}
}

func TestReleasePlanCoversSharedVariables(t *testing.T) {
	rt, db, root, _ := newStoppedEnvRouter(t, true, true)
	keepReleased(t, rt, db)
	shown := pending(t, rt, root).Released.Plan
	if err := db.SetProjectEnvVars(context.Background(), "proj_1", map[string]string{"REGION": "eu-secret-place"}); err != nil {
		t.Fatal(err)
	}
	rel := pending(t, rt, root).Released
	i := slices.IndexFunc(rel.Changes, func(c pendingChange) bool { return c.Kind == pendingKindShared })
	if i < 0 || !slices.Equal(rel.Changes[i].Keys, []string{"REGION"}) || rel.Waiting != 2 {
		t.Errorf("changes = %+v, want the shared variable named", rel.Changes)
	}
	rec := serve(rt, authedRequest(t, root, http.MethodPost, "/api/v1/apps/web/start?release_changes="+url.QueryEscape(shown), ""))
	if rec.Code != http.StatusConflict || !startTestStopped(t, db) {
		t.Errorf("release of a plan from before the shared edit = %d", rec.Code)
	}
	if body := serve(rt, authedRequest(t, root, http.MethodGet, "/api/v1/apps/web/pending-changes", "")).Body.String(); strings.Contains(body, "eu-secret-place") {
		t.Error("a shared value is in the response")
	}
}

func TestComposeDeployRecreatesWaitingMember(t *testing.T) {
	addVolume := func(svc *store.DesiredService) {
		svc.Volumes = []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/data"}}
	}
	for _, tc := range []struct {
		name           string
		dirty, stopped bool
		deploy         func(*store.DesiredService)
		want           bool
	}{
		{"nothing changed", false, false, nil, false},
		{"mount changed by the deploy", false, false, addVolume, true},
		{"earlier dashboard edit", true, false, nil, true},
		{"earlier edit of a stopped member", true, true, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _ := newEnvRestartRouter(t, true, tc.dirty)
			keepReleased(t, rt, db)
			ctx := context.Background()
			if err := db.UpdateServiceSuspended(ctx, "web", tc.stopped); err != nil {
				t.Fatal(err)
			}
			prev := webService(t, db)
			if tc.deploy != nil {
				saveWeb(t, db, tc.deploy)
			}
			rt.recreateIfConfigChanged(ctx, []store.DesiredService{prev}, webService(t, db), false)
			now := webService(t, db)
			if got := now.RestartNonce != prev.RestartNonce; got != tc.want || copyMatches(t, rt, db) == tc.want {
				t.Errorf("recreated = %v, copy still in use = %v, want recreated = %v", got, copyMatches(t, rt, db), tc.want)
			}
			if now.Suspended != tc.stopped {
				t.Error("the deploy changed whether the member runs")
			}
		})
	}
}

func TestReleasedVolumeMovesAndIsNotCleanedUp(t *testing.T) {
	rt, db, _ := newEnvRestartRouter(t, true, false)
	ctx := context.Background()
	saveWeb(t, db, func(svc *store.DesiredService) {
		svc.Volumes = []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/data"}}
	})
	keepReleased(t, rt, db)
	if err := db.UpdateServiceVolumes(ctx, "web", nil); err != nil {
		t.Fatal(err)
	}
	inUse := func() bool {
		names, err := rt.desiredVolumeNames(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return names["app-web-data"]
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if got, err := rt.moveVolumes(r, store.NodeMoveKindApp, "web"); err != nil || !slices.Equal(got, []string{"app-web-data"}) {
		t.Errorf("volumes to move = %v, %v, want the released one", got, err)
	}
	if !inUse() {
		t.Error("the released volume is offered for cleanup")
	}

	rec, err := db.GetReleasedRecord(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceReleasedSealed(ctx, "web", rec.Sealed, []byte("broken")); err != nil {
		t.Fatal(err)
	}
	if got, err := rt.moveVolumes(r, store.NodeMoveKindApp, "web"); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("move with an unreadable copy = %v, %v, want it refused", got, err)
	}
	if !inUse() {
		t.Error("the volume of an unreadable copy is offered for cleanup")
	}

	if _, err := db.ExecContext(ctx, `UPDATE released_settings SET volumes = 'damaged'`); err != nil {
		t.Fatal(err)
	}
	if names, err := rt.desiredVolumeNames(ctx); err != nil || !store.VolumeListed(names, "app-web-data") {
		t.Errorf("volume kept with a damaged list = false, %v", err)
	}
	use, err := rt.volumeUse(ctx, "", "")
	if err != nil || use.leftover("", "app-web-data") || !use.leftover("", "app-other-data") {
		t.Errorf("leftovers with a damaged list are wrong: %v", err)
	}
}

func TestRotationWithUnreadableCopy(t *testing.T) {
	for _, protected := range []bool{false, true} {
		rt, db, _ := newEnvRestartRouter(t, protected, false)
		rt.SetSecretRotation(db, 5, 0)
		keepReleased(t, rt, db)
		ctx := context.Background()
		if err := rt.secrets.(*secrets.Manager).SetValue(ctx, "web", "TOKEN", "old-token"); err != nil {
			t.Fatal(err)
		}
		if err := db.UpsertSecretRotationPolicy(ctx, store.SecretRotationPolicy{ServiceName: "web", EnvKey: "TOKEN", IntervalDays: 30}, time.Now()); err != nil {
			t.Fatal(err)
		}
		rec, err := db.GetReleasedRecord(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.ReplaceReleasedSealed(ctx, "web", rec.Sealed, []byte("broken")); err != nil {
			t.Fatal(err)
		}
		before := webService(t, db).RestartNonce
		_, err = rt.rotation.Load().engine.RotateNow(ctx, "web", "TOKEN", "new-token", "root")
		restarted := webService(t, db).RestartNonce != before
		if (err != nil) != protected || restarted == protected || copyMatches(t, rt, db) != protected {
			t.Errorf("protected %v: error %v, restarted %v, copy in use %v", protected, err, restarted, copyMatches(t, rt, db))
		}
		if v, err := rt.secrets.(*secrets.Manager).Resolve(ctx, "web", "TOKEN"); err != nil || v != "new-token" {
			t.Errorf("protected %v: the restart does not find the new value: %v", protected, err)
		}
	}
}

func TestSameImageBuildKeepsCopyOfStoppedApp(t *testing.T) {
	for _, changed := range []bool{false, true} {
		rt, db, _ := newEnvRestartRouter(t, true, false)
		keepReleased(t, rt, db)
		ctx := context.Background()
		if err := db.UpdateServiceSuspended(ctx, "web", true); err != nil {
			t.Fatal(err)
		}
		keep := rt.ReleaseKeeper(ctx, "web")
		if keep == nil {
			t.Fatal("no keeper for a stopped app with a copy")
		}
		svc := webService(t, db)
		if changed {
			svc.Env = map[string]string{"A": "2"}
		}
		if err := db.SaveDesiredServiceOrdered(ctx, svc, store.DeployOrder{Sequence: 1}, nil); err != nil {
			t.Fatal(err)
		}
		if copyMatches(t, rt, db) {
			t.Fatal("the deploy did not retire the copy, so this proves nothing")
		}
		keep(ctx)
		if got := copyMatches(t, rt, db); got == changed {
			t.Errorf("build with changes %v: copy in use = %v", changed, got)
		}
	}
}
