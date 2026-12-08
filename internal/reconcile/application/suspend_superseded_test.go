package application

import (
	"context"
	"testing"
	"time"
)

// A wake that lands while a sleep pass removes the containers must not drop
// that pass's verdict: the stored Ready would stay True for a stopped app and
// the next Ready would look unchanged, so a held request never saw the wake finish.
func TestSuspendPassSupersededByWakeKeepsItsVerdict(t *testing.T) {
	g := newGateServer(t, true)
	desired := takeoverDesired("img:v2", time.Second)
	desired.Suspended = true
	rig := newTakeoverRig(t, g, desired, false)
	rig.rt.seed(rig.v2, true)
	woken := *desired
	woken.Suspended = false
	rig.st.afterFirst = &woken
	res, err := rig.controller().Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := runningCount(rig.rt); got != 0 {
		t.Fatalf("%d containers running after the suspend pass", got)
	}
	if len(res.Conditions) == 0 || res.Conditions[0].Reason != "Suspended" {
		t.Fatalf("conditions %+v, want the Suspended verdict kept", res.Conditions)
	}
}
