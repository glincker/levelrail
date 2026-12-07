package appsleep

import (
	"context"
	"testing"
	"time"
)

func TestWakeOfUnrecordedStackSleepStartsEveryMember(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	apps, sleep := newStackApps(), stackSleepRows(now.Add(-time.Hour))
	// Asleep across the upgrade: the sleep stopped the whole stack but recorded nothing.
	delete(sleep.rows, "shop-db")
	for n := range apps.svcs {
		apps.suspended[n] = true
		if r, ok := sleep.rows[n]; ok {
			r.Sleeping, r.StackUnrecorded = true, true
		}
	}
	if got := WakeTarget(context.Background(), sleep, apps, "shop-db"); got == "shop-db" {
		t.Fatal("a member with no row of its own must wake through a sleeping lead")
	}
	woke, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now)
	if err != nil || !woke {
		t.Fatalf("woke=%v err=%v", woke, err)
	}
	for n := range apps.svcs {
		if apps.suspended[n] {
			t.Errorf("%s stayed stopped after the wake", n)
		}
	}
}
