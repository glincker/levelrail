package nodemove

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// cancelExec calls hook when the named operation starts, then waits if the
// hook asks for it, like a long copy that ends only when it is interrupted.
type cancelExec struct {
	*fakeExec
	at   string
	hook func()
	wait bool
}

func (e *cancelExec) during(ctx context.Context, op string) error {
	if op != e.at {
		return nil
	}
	e.at = ""
	e.hook()
	if e.wait {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (e *cancelExec) Preflight(ctx context.Context, m store.NodeMove) error {
	return errors.Join(e.fakeExec.Preflight(ctx, m), e.during(ctx, "preflight"))
}

func (e *cancelExec) PrePull(ctx context.Context, m store.NodeMove) (string, error) {
	d, err := e.fakeExec.PrePull(ctx, m)
	return d, errors.Join(err, e.during(ctx, "prepull"))
}

func (e *cancelExec) Stop(ctx context.Context, kind, name, node string) error {
	return errors.Join(e.fakeExec.Stop(ctx, kind, name, node), e.during(ctx, "stop"), ctx.Err())
}

func (e *cancelExec) CopyVolume(ctx context.Context, from, to, v string) error {
	return errors.Join(e.fakeExec.CopyVolume(ctx, from, to, v), e.during(ctx, "copy"))
}

func (e *cancelExec) Place(ctx context.Context, kind, name, node string) error {
	return errors.Join(e.fakeExec.Place(ctx, kind, name, node), e.during(ctx, "place"))
}

func TestCancel(t *testing.T) {
	back := "resume main"
	tests := []struct {
		at       string
		wait     bool
		stateful bool
		wantOps  string
		refused  bool
	}{
		{at: "preflight", stateful: true, wantOps: "preflight main"},
		{at: "prepull", wait: true, stateful: true, wantOps: "preflight main"},
		{at: "prepull", wantOps: "preflight main"},
		{at: "stop", stateful: true, wantOps: "preflight main|stop main@a|" + back},
		{at: "copy", wait: true, stateful: true, wantOps: "preflight main|stop main@a|copy v a>b|" + back + "|rmvol v@b"},
		// The copy ended just as the cancel came in: it must still not be placed.
		{at: "copy", stateful: true, wantOps: "preflight main|stop main@a|copy v a>b|" + back + "|rmvol v@b"},
		{at: "place", stateful: true, wantOps: "preflight main|stop main@a|copy v a>b|place main@b|resume main|finalize main", refused: true},
	}
	for _, tt := range tests {
		// No "#" in names: the temp path goes into a SQLite URI, which would cut it there.
		t.Run(fmt.Sprintf("%s_wait_%t", tt.at, tt.wait), func(t *testing.T) {
			s, c := openStore(t), &clock{t: time.Unix(1_700_000_000, 0)}
			e := &cancelExec{fakeExec: newFakeExec(), at: tt.at, wait: tt.wait}
			req := Request{Kind: "app", Resource: "main", FromNodeID: "a", ToNodeID: "b"}
			if tt.stateful {
				req.Kind, req.Volumes, e.missing = "database", []string{"v"}, []string{"v"}
			}
			r := newRunner(s, e, c)
			m, err := r.Start(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			var cancelErr error
			e.hook = func() { _, cancelErr = r.Cancel(context.Background(), m.ID) }
			got := runUntilDone(t, r, s, m.ID, c)
			if ops := strings.Join(e.ops(), "|"); ops != tt.wantOps {
				t.Fatalf("ops  %s\nwant %s", ops, tt.wantOps)
			}
			var refused *CancelRefusedError
			if errors.As(cancelErr, &refused) != tt.refused || (!tt.refused && cancelErr != nil) {
				t.Fatalf("Cancel = %v, want refused %v", cancelErr, tt.refused)
			}
			if tt.refused {
				if got.Status != store.NodeMoveStatusSucceeded {
					t.Fatalf("status = %s, a refused cancel must not disturb the move", got.Status)
				}
				return
			}
			if got.Status != store.NodeMoveStatusRolledBack || got.Error != canceledMessage || !CancelRequested(got) {
				t.Fatalf("move = %s %q steps %+v", got.Status, got.Error, got.Steps)
			}
			for _, step := range got.Steps {
				if step.Outcome == OutcomeFailed || step.Outcome == OutcomeRetry {
					t.Fatalf("history shows the interrupt as an error: %+v", step)
				}
			}
			if _, err := r.Cancel(context.Background(), m.ID); !errors.As(err, &refused) {
				t.Fatalf("cancel of an ended move = %v, want refused", err)
			}
		})
	}
}

func TestCancelSurvivesARestart(t *testing.T) {
	s, f := openStore(t), newFakeExec()
	f.fail["copy"] = 1
	c := &clock{t: time.Unix(1_700_000_000, 0)}
	first, m := startDatabaseMove(t, s, f, c)
	if _, err := first.Advance(context.Background(), m.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := first.Cancel(context.Background(), m.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
	}
	got := runUntilDone(t, newRunner(s, f, c), s, m.ID, c)
	want := "preflight main|stop main@a|copy v a>b|resume main"
	if ops := strings.Join(f.ops(), "|"); got.Status != store.NodeMoveStatusRolledBack || ops != want {
		t.Fatalf("status %s\nops  %s\nwant %s", got.Status, ops, want)
	}
}
