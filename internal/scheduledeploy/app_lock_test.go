package scheduledeploy

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type lockedApps struct{ fakeFreezeStore }

func (*lockedApps) GetAppProtection(context.Context, string) (*store.AppProtection, error) {
	return &store.AppProtection{Reason: "demo week"}, nil
}

func TestScheduler_Tick_ProtectedAppIsSkippedWithReason(t *testing.T) {
	fakeStore := newFakeScheduleStore(appSchedule("web"))
	trigger := &fakeTrigger{}
	s := NewScheduler(fakeStore, &lockedApps{}, trigger, nil)
	for _, hour := range []int{1, 3} {
		s.Now = func() time.Time { return time.Date(2026, 8, 15, hour, 0, 0, 0, time.UTC) }
		mustTick(t, s)
	}
	if trigger.count() != 0 {
		t.Fatalf("protected app was deployed %d times", trigger.count())
	}
	if hist := fakeStore.webHistory(); len(hist) != 1 || !strings.Contains(hist[0].Reason, "demo week") {
		t.Fatalf("history = %+v, want one skip that names the reason", hist)
	}
}
