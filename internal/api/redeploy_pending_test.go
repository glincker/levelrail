package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRedeploySameImageAppliesPendingChanges(t *testing.T) {
	cases := []struct {
		name     string
		change   func(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie)
		recreate bool
	}{
		{"unchanged", func(*testing.T, *Router, *store.DB, *http.Cookie) {}, false},
		{"secret set", func(t *testing.T, rt *Router, _ *store.DB, cookie *http.Cookie) {
			if code := tlJSON(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/secrets/TOKEN", `{"value":"v"}`, nil); code != http.StatusNoContent {
				t.Fatalf("set secret = %d", code)
			}
		}, true},
		{"volume added", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			if err := db.UpdateServiceVolumes(context.Background(), "web", []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/data"}}); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"bind mount added", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			saveWeb(t, db, func(s *store.DesiredService) {
				s.BindMounts = []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/data"}}
			})
		}, true},
		{"published port added", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			saveWeb(t, db, func(s *store.DesiredService) {
				s.PublishedPorts = []store.PublishedPort{{ContainerPort: 25, HostPort: 2525}}
			})
		}, true},
		{"snapshot from an older version", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			dropMountPortFields(t, db, time.Minute)
		}, false},
		{"older snapshot completed with nothing saved since", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			a := dropMountPortFields(t, db, time.Minute)
			backfillWeb(t, db, a.Release)
		}, false},
		{"bind mount added before the older snapshot was completed", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			a := dropMountPortFields(t, db, -time.Minute)
			saveWeb(t, db, func(s *store.DesiredService) {
				s.BindMounts = []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/data"}}
			})
			backfillWeb(t, db, a.Release)
		}, true},
		{"bind mount added after the older snapshot was completed", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			a := dropMountPortFields(t, db, time.Minute)
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil {
				t.Fatal(err)
			}
			complete := func() {
				if err := db.BackfillAppliedFields(context.Background(), "web", a.Release, store.AppliedMountPortFields(*svc)); err != nil {
					t.Fatal(err)
				}
			}
			complete()
			saveWeb(t, db, func(s *store.DesiredService) {
				s.BindMounts = []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/data"}}
				svc = s
			})
			// A second pass must not record the unapplied mount as applied.
			complete()
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := newTimelineRouter(t)
			snapshotFor(t, db, nil)
			tc.change(t, rt, db, cookie)
			before, err := db.GetDesiredService(context.Background(), "web")
			if err != nil {
				t.Fatal(err)
			}
			if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:1"}`, nil); code != http.StatusAccepted {
				t.Fatalf("redeploy = %d", code)
			}
			after, err := db.GetDesiredService(context.Background(), "web")
			if err != nil {
				t.Fatal(err)
			}
			if got := after.RestartNonce != before.RestartNonce; got != tc.recreate {
				t.Errorf("recreated = %v, want %v", got, tc.recreate)
			}
		})
	}
}

func TestRepeatedRedeployRecreatesOnceWhileInFlight(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)
	ctx := context.Background()
	snapshotFor(t, db, nil)
	setSecret := func(value string) {
		t.Helper()
		if code := tlJSON(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/secrets/TOKEN", `{"value":"`+value+`"}`, nil); code != http.StatusNoContent {
			t.Fatalf("set secret = %d", code)
		}
	}
	redeploy := func(step string, recreate bool) {
		t.Helper()
		before, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:1"}`, nil); code != http.StatusAccepted {
			t.Fatalf("%s: redeploy = %d", step, code)
		}
		after, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if got := after.RestartNonce != before.RestartNonce; got != recreate {
			t.Errorf("%s: recreated = %v, want %v", step, got, recreate)
		}
	}
	setSecret("one")
	redeploy("secret set", true)
	redeploy("rollout in flight", false)
	setSecret("two")
	redeploy("changed during the rollout", true)
	snapshotFor(t, db, map[string]string{"TOKEN": "two"})
	redeploy("live", false)
	setSecret("three")
	redeploy("changed after it went live", true)
}

func TestSameImageRollbackKeepsOwedRestart(t *testing.T) {
	rt, db, _ := newTimelineRouter(t)
	ctx := context.Background()
	snapshotFor(t, db, nil)
	stored, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	restored := *stored
	if rt.redeployNeedsRecreate(ctx, restored) {
		t.Fatal("clean app would be recreated")
	}
	stored.EnvDirty = true
	if err := db.SaveDesiredService(ctx, *stored); err != nil {
		t.Fatal(err)
	}
	if !rt.redeployNeedsRecreate(ctx, restored) {
		t.Error("the stored latch was ignored for a restored config")
	}
}

func backfillWeb(t *testing.T, db *store.DB, release string) {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.BackfillAppliedFields(context.Background(), "web", release, store.AppliedMountPortFields(*svc)); err != nil {
		t.Fatal(err)
	}
}

func saveWeb(t *testing.T, db *store.DB, change func(*store.DesiredService)) {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	change(svc)
	if err := db.SaveDesiredService(context.Background(), *svc); err != nil {
		t.Fatal(err)
	}
}

// dropMountPortFields turns web's snapshot into one from before mounts and ports were recorded, of a container that
// went live at the given offset from now.
func dropMountPortFields(t *testing.T, db *store.DB, live time.Duration) *store.AppliedConfig {
	t.Helper()
	a, err := db.GetAppliedConfig(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	a.AppliedAt = time.Now().Add(live)
	delete(a.Fields, store.AppliedFieldBindMounts)
	delete(a.Fields, store.AppliedFieldPublishedPorts)
	if err := db.SaveAppliedConfig(context.Background(), *a); err != nil {
		t.Fatal(err)
	}
	return a
}
