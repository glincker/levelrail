package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSleepScheduleRefusedByNetworkAndMFARules(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedSleepingApp(t, db, "web")
	user := storeUserWithAbilitiesForTest(t, db, "operate@example.com", []string{AbilityRead, AbilityDeploy})
	s := store.SleepSchedule{Name: "n", Apps: []string{"web"}, PrincipalType: store.PrincipalTypeUser, PrincipalID: user.ID}
	for _, tc := range []struct {
		policy store.SessionPolicy
		want   string
	}{
		{store.SessionPolicy{IPAllowlist: []string{"10.0.0.0/8"}}, "network addresses"},
		{store.SessionPolicy{RequireMFA: true}, "two-factor"},
	} {
		tc.policy.TeamID, tc.policy.UpdatedAt = store.DefaultTeamID, time.Now()
		if err := db.SaveSessionPolicy(ctx, tc.policy); err != nil {
			t.Fatal(err)
		}
		if got := rt.runSleepSchedule(ctx, s, sleepActionWake); !strings.HasPrefix(got, "wake refused") || !strings.Contains(got, tc.want) {
			t.Fatal(got)
		}
	}
}
