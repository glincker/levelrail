package nodefailure

import (
	"context"
	"testing"
	"time"
)

type auditRow struct{ action, detail string }

type recExec struct {
	*fakeExec
	rows []auditRow
}

func (e *recExec) Audit(_ context.Context, action, detail string) {
	e.rows = append(e.rows, auditRow{action, detail})
}

func TestControllerTransitionsBecomeTimelineRows(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, _, fe, now := setup(seen)
	rec := &recExec{fakeExec: fe}
	c.exec = rec
	ctx := context.Background()

	*now = seen.Add(2 * time.Minute)
	c.Tick(ctx)

	phases := map[string]bool{}
	moved := false
	for _, r := range rec.rows {
		ev, node, ok := ParseAuditEvent(r.action, r.detail)
		if !ok || node != "n1" {
			t.Fatalf("row %q %q did not parse for n1: %+v %q", r.action, r.detail, ev, node)
		}
		phases[ev.Phase] = true
		if ev.Action == "move" && ev.Name == "web" && ev.Target == "n2" {
			moved = true
		}
	}
	if !phases["unreachable"] || !moved {
		t.Fatalf("want an unreachable phase and the web move, got %v moved=%v rows=%v", phases, moved, rec.rows)
	}
}
