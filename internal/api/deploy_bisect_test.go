package api

import (
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPlanBisectNarrowsToTheBreakingRelease(t *testing.T) {
	var attempts []store.DeployAttempt
	add := func(id, image, status string) {
		attempts = append(attempts, store.DeployAttempt{ID: id, Image: image, Status: status, StartedAt: time.Unix(int64(len(attempts)), 0)})
	}
	for i := range 7 {
		add("d"+strconv.Itoa(i), "app:"+strconv.Itoa(i), store.DeployAttemptStatusSucceeded)
	}
	add("f", "app:broken-build", store.DeployAttemptStatusFailed)
	add("again", "app:0", store.DeployAttemptStatusSucceeded) // a rollback is not a new release

	m := bisectMarks{good: []string{"d0"}, bad: []string{"d6"}}
	for steps := 0; ; steps++ {
		out, err := planBisect(attempts, m)
		if err != nil {
			t.Fatal(err)
		}
		if out.Culprit != nil {
			if out.Culprit.DeployID != "d4" || steps > 3 {
				t.Fatalf("culprit %s after %d steps", out.Culprit.DeployID, steps)
			}
			break
		}
		if i, _ := strconv.Atoi(out.Next.DeployID[1:]); i >= 4 {
			m.bad = append(m.bad, out.Next.DeployID)
		} else {
			m.good = append(m.good, out.Next.DeployID)
		}
	}

	out, err := planBisect(attempts, bisectMarks{good: []string{"again"}, bad: []string{"d2"}, skip: []string{"d1"}})
	if err != nil || out.Culprit != nil || len(out.Suspects) != 2 {
		t.Fatalf("skipped release should leave two suspects: %+v %v", out, err)
	}
	for _, bad := range []bisectMarks{{good: []string{"d3"}, bad: []string{"d1"}}, {good: []string{"d0"}}, {good: []string{"f"}, bad: []string{"d6"}}} {
		if _, err := planBisect(attempts, bad); err == nil {
			t.Fatalf("marks %+v should be refused", bad)
		}
	}
}
