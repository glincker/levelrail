package scheduledeploy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeOneShotStore struct {
	rows   []store.ScheduledDeploy
	status map[string]string
	reason map[string]string
}

func (f *fakeOneShotStore) ListDueScheduledDeploys(_ context.Context, now, stale time.Time) ([]store.ScheduledDeploy, error) {
	var out []store.ScheduledDeploy
	for _, r := range f.rows {
		cur := f.status[r.ID]
		if (cur == store.ScheduledDeployPending && !r.RunAt.After(now)) || (cur == store.ScheduledDeployRunning && !r.RunAt.After(stale)) {
			r.Status = cur
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeOneShotStore) ClaimScheduledDeploy(_ context.Context, id string, seen, _ time.Time) error {
	for _, r := range f.rows {
		if r.ID == id && !r.UpdatedAt.Equal(seen) {
			return store.ErrScheduledDeployNotPending
		}
	}
	if f.status[id] != store.ScheduledDeployPending {
		return store.ErrScheduledDeployNotPending
	}
	f.status[id] = store.ScheduledDeployRunning
	return nil
}

func (f *fakeOneShotStore) RequeueScheduledDeploy(_ context.Context, id string, _ time.Time) error {
	if f.status[id] != store.ScheduledDeployRunning {
		return store.ErrScheduledDeployNotPending
	}
	f.status[id] = store.ScheduledDeployPending
	return nil
}

func (f *fakeOneShotStore) FinishScheduledDeploy(_ context.Context, id, status, reason, _ string, _ time.Time) error {
	f.status[id], f.reason[id] = status, reason
	return nil
}

type fakeExec struct {
	calls []string
	err   error
	appr  string
}

func (e *fakeExec) ExecuteScheduledDeploy(_ context.Context, d store.ScheduledDeploy) (Outcome, error) {
	e.calls = append(e.calls, d.ID)
	return Outcome{ApprovalID: e.appr, Message: "ok"}, e.err
}

type fakeNotify struct{ statuses []string }

func (n *fakeNotify) NotifyScheduledDeploy(_ context.Context, _ store.ScheduledDeploy, status, _ string) {
	n.statuses = append(n.statuses, status)
}

func TestOneShotRunnerTick(t *testing.T) {
	runAt := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		now        time.Time
		initial    string
		freeze     bool
		execErr    error
		approval   string
		want       string
		wantCalls  int
		wantNotify bool
	}{
		{name: "not due", now: runAt.Add(-time.Minute), initial: store.ScheduledDeployPending, want: store.ScheduledDeployPending},
		{name: "due fires", now: runAt.Add(time.Second), initial: store.ScheduledDeployPending, want: store.ScheduledDeployFired, wantCalls: 1},
		{name: "within grace after restart", now: runAt.Add(4 * time.Minute), initial: store.ScheduledDeployPending, want: store.ScheduledDeployFired, wantCalls: 1},
		{name: "beyond grace is missed", now: runAt.Add(10 * time.Minute), initial: store.ScheduledDeployPending, want: store.ScheduledDeployMissed, wantNotify: true},
		{name: "canceled is ignored", now: runAt.Add(time.Second), initial: store.ScheduledDeployCanceled, want: store.ScheduledDeployCanceled},
		{name: "frozen is skipped", now: runAt.Add(time.Second), initial: store.ScheduledDeployPending, freeze: true, want: store.ScheduledDeploySkippedFreeze, wantNotify: true},
		{name: "exec error fails", now: runAt.Add(time.Second), initial: store.ScheduledDeployPending, execErr: errors.New("boom"), want: store.ScheduledDeployFailed, wantCalls: 1, wantNotify: true},
		{name: "approval pending", now: runAt.Add(time.Second), initial: store.ScheduledDeployPending, approval: "appr_1", want: store.ScheduledDeployPendingApproval, wantCalls: 1},
		{name: "stale running closed not retried", now: runAt.Add(2 * time.Hour), initial: store.ScheduledDeployRunning, want: store.ScheduledDeployFailed, wantNotify: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeOneShotStore{
				rows:   []store.ScheduledDeploy{{ID: "d1", ServiceName: "web", RunAt: runAt, UpdatedAt: runAt.Add(-time.Hour)}},
				status: map[string]string{"d1": tc.initial}, reason: map[string]string{},
			}
			ex, nt := &fakeExec{err: tc.execErr, appr: tc.approval}, &fakeNotify{}
			r := &OneShotRunner{Store: st, Exec: ex, Notify: nt, Now: func() time.Time { return tc.now }, Grace: 5 * time.Minute, StaleRun: 30 * time.Minute}
			if tc.freeze {
				r.Freeze = &fakeFreezeStore{windows: []store.DeployFreezeWindow{{ID: "fw_1", Scope: store.DeployFreezeScopeApp("web"), Cron: "0 0 * * *", Duration: 24 * time.Hour, Reason: "launch"}}}
			}
			_ = r.Tick(context.Background())
			if st.status["d1"] != tc.want {
				t.Errorf("status = %q (%s), want %q", st.status["d1"], st.reason["d1"], tc.want)
			}
			if len(ex.calls) != tc.wantCalls {
				t.Errorf("exec calls = %d, want %d", len(ex.calls), tc.wantCalls)
			}
			if (len(nt.statuses) > 0) != tc.wantNotify {
				t.Errorf("notified = %v, want %v", nt.statuses, tc.wantNotify)
			}
			_ = r.Tick(context.Background())
			if len(ex.calls) > 1 {
				t.Errorf("second tick re-executed: %d calls", len(ex.calls))
			}
		})
	}
}

// slowExec moves the clock forward while it deploys.
type slowExec struct {
	fakeExec
	clock *time.Time
	until time.Time
}

func (e *slowExec) ExecuteScheduledDeploy(ctx context.Context, d store.ScheduledDeploy) (Outcome, error) {
	*e.clock = e.until
	return e.fakeExec.ExecuteScheduledDeploy(ctx, d)
}

func TestOneShotRunnerChecksGraceAfterASlowRow(t *testing.T) {
	runAt := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	st := &fakeOneShotStore{
		rows:   []store.ScheduledDeploy{{ID: "d1", ServiceName: "web", RunAt: runAt}, {ID: "d2", ServiceName: "api", RunAt: runAt}},
		status: map[string]string{"d1": store.ScheduledDeployPending, "d2": store.ScheduledDeployPending}, reason: map[string]string{},
	}
	now := runAt.Add(time.Second)
	ex := &slowExec{clock: &now, until: runAt.Add(10 * time.Minute)}
	r := &OneShotRunner{Store: st, Exec: ex, Now: func() time.Time { return now }, Grace: 5 * time.Minute, StaleRun: 30 * time.Minute}
	if err := r.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st.status["d2"] != store.ScheduledDeployMissed || len(ex.calls) != 1 {
		t.Errorf("second row = %s after %d calls, want missed after 1", st.status["d2"], len(ex.calls))
	}
}

func TestOneShotRunnerBusyAppStaysPendingUntilGrace(t *testing.T) {
	runAt := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		later time.Duration
		busy  bool
		want  string
		calls int
	}{
		{name: "app free again fires", later: 2 * time.Minute, want: store.ScheduledDeployFired, calls: 2},
		{name: "still busy past grace is missed", later: 10 * time.Minute, busy: true, want: store.ScheduledDeployMissed, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeOneShotStore{
				rows:   []store.ScheduledDeploy{{ID: "d1", ServiceName: "web", RunAt: runAt, UpdatedAt: runAt.Add(-time.Hour)}},
				status: map[string]string{"d1": store.ScheduledDeployPending}, reason: map[string]string{},
			}
			ex, nt := &fakeExec{err: ErrBusy}, &fakeNotify{}
			now := runAt.Add(time.Second)
			r := &OneShotRunner{Store: st, Exec: ex, Notify: nt, Now: func() time.Time { return now }, Grace: 5 * time.Minute, StaleRun: 30 * time.Minute}
			if err := r.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			if st.status["d1"] != store.ScheduledDeployPending || len(nt.statuses) != 0 {
				t.Fatalf("busy: status = %s, notified %v; want pending and quiet", st.status["d1"], nt.statuses)
			}
			now = runAt.Add(tc.later)
			if !tc.busy {
				ex.err = nil
			}
			if err := r.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			if st.status["d1"] != tc.want || len(ex.calls) != tc.calls {
				t.Errorf("status = %s after %d calls, want %s after %d", st.status["d1"], len(ex.calls), tc.want, tc.calls)
			}
		})
	}
}
