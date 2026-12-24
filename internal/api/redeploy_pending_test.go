package api

import (
	"context"
	"net/http"
	"testing"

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
