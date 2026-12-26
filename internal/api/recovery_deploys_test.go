package api

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedDeployForRecovery(t *testing.T, db *store.DB, id, status, errText string, at time.Time) {
	t.Helper()
	recoveryMust(t, db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: id, ServiceName: "web", Image: "img:1",
		Source: store.DeployAttemptSourceGitPush, Status: status, StartedAt: at, FinishedAt: &at}))
	recoveryMust(t, db.FinishDeployAttempt(context.Background(), id, status, at, errText))
}

func deployRecoveryForTest(t *testing.T, rt *Router, cookie *http.Cookie) []recoveryItem {
	t.Helper()
	return recoveryKindForTest(t, getRecoveryForTest(t, rt, cookie, "?kind=deploy"), recoveryKindDeploy).Items
}

func TestRecovery_Deploys(t *testing.T) {
	const push = "failed to push image: connection refused"
	tests := []struct {
		name, errText string
		newer         bool
		want          int
		pick          []string
	}{
		{"outage failure", push, false, 1, nil},
		{"error in the code", "failed to compile", false, 1, []string{recoveryBuildError}},
		{"a newer attempt", push, true, 0, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, at := recoveryRouterForTest(t)
			seedDeployForRecovery(t, db, "dep_1", store.DeployAttemptStatusFailed, tc.errText, at)
			if tc.newer {
				seedDeployForRecovery(t, db, "dep_2", store.DeployAttemptStatusSucceeded, "", at.Add(time.Minute))
			}
			items := deployRecoveryForTest(t, rt, cookie)
			if len(items) != tc.want {
				t.Fatalf("items = %+v, want %d", items, tc.want)
			}
			if tc.want == 1 && (!items[0].CanRerun || !slices.Equal(items[0].PickReasons, tc.pick)) {
				t.Errorf("item = %+v, want pick %v", items[0], tc.pick)
			}
		})
	}
}

func TestRecovery_DeployNeedsDeployAbility(t *testing.T) {
	rt, db, _, at := recoveryRouterForTest(t)
	seedDeployForRecovery(t, db, "dep_1", store.DeployAttemptStatusFailed, "failed to push", at)
	u := storeUserWithAbilitiesForTest(t, db, "reader@recovery.test", []string{AbilityRead})
	items := deployRecoveryForTest(t, rt, sessionCookieForTest(t, rt, u.ID))
	if len(items) != 1 || items[0].CanRerun || items[0].Blocked != recoveryNoPermission {
		t.Errorf("items = %+v, want no permission", items)
	}
}
