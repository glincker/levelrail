package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSleepWakeRefusedForExpiredAndMovingApps(t *testing.T) {
	ctx := context.Background()
	rt, db := newExpiryRouter(t, false)
	seedSleepingApp(t, db, "tmp")
	setExpired(t, db, "tmp", nil)
	sweepTimes(t, rt, time.Now(), time.Now().Add(48*time.Hour))
	assertNotSleeping(t, db, "tmp")

	seedSleepingApp(t, db, "mover")
	if err := db.StartAppVolumeMove(ctx, store.AppVolumeMove{ID: "mv1", ServiceName: "mover", StartedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	user := storeUserWithAbilitiesForTest(t, db, "operate@example.com", []string{AbilityRead, AbilityDeploy})
	actor, err := rt.scheduleActor(ctx, store.PrincipalTypeUser, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := rt.planSleepBulk(ctx, actor, sleepBulkRequest{Action: sleepActionWake, Apps: []string{"tmp", "mover"}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"tmp": "expired", "mover": "move_in_progress"}
	for _, it := range plan.Items {
		if it.Status != bulkBlocked || len(it.Reasons) != 1 || it.Reasons[0].Code != want[it.Name] {
			t.Fatalf("item = %+v", it)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, user.ID), http.MethodPost, "/api/v1/apps/"+it.Name+"/sleep/wake", ""))
		if rec.Code != http.StatusConflict {
			t.Fatalf("wake %s = %d %s", it.Name, rec.Code, rec.Body.String())
		}
	}
}
