package scheduledtask

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeSleepReader struct {
	sleeping bool
	err      error
}

func (f fakeSleepReader) GetAppSleep(context.Context, string) (store.AppSleep, error) {
	return store.AppSleep{Sleeping: f.sleeping}, f.err
}

type pausedAppStore struct {
	*fakeAppStore
	held bool
	err  error
}

func (p pausedAppStore) RestorePauseHeld(context.Context, string) (bool, error) { return p.held, p.err }

func TestRunner_AppHeldByADatabaseRestore(t *testing.T) {
	for name, tc := range map[string]struct {
		trigger, mode string
		held          bool
		err           error
		skipped       bool
	}{
		"sleeping app":     {store.ScheduledTaskTriggerSchedule, store.ScheduledTaskModeExec, true, nil, true},
		"manual fresh run": {store.ScheduledTaskTriggerManual, store.ScheduledTaskModeFresh, true, nil, true},
		"unreadable":       {store.ScheduledTaskTriggerSchedule, store.ScheduledTaskModeExec, false, errors.New("db"), true},
		"no restore":       {store.ScheduledTaskTriggerSchedule, store.ScheduledTaskModeExec, false, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			apps := &fakeAppStore{svc: store.DesiredService{Name: "web", Image: "levelrail/web:1", ExecEnabled: true, Suspended: true}}
			runs := &fakeRunStore{}
			rt := &fakeRuntime{
				inspectState: &docker.ContainerState{ID: "c1", Running: true},
				execReader:   io.NopCloser(strings.NewReader("hello\n")),
			}
			r := newTestRunner(apps, runs, rt, nil)
			r.Apps = pausedAppStore{fakeAppStore: apps, held: tc.held, err: tc.err}
			r.AppSleep = fakeSleepReader{sleeping: true}
			task := testTask()
			task.Mode = tc.mode
			if err := r.RunTrigger(context.Background(), task, Trigger{Kind: tc.trigger}); err != nil {
				t.Fatalf("RunTrigger() error = %v", err)
			}
			calls := runs.snapshot()
			if len(calls) != 1 || (calls[0].status == store.ScheduledTaskStatusSkippedStopped) != tc.skipped || (rt.gotCmd == nil) != tc.skipped {
				t.Fatalf("recorded = %+v, ran = %v, want skipped %v", calls, rt.gotCmd != nil, tc.skipped)
			}
		})
	}
}

func TestRunner_StoppedApp(t *testing.T) {
	cases := []struct {
		name    string
		trigger string
		mode    string
		sleep   fakeSleepReader
		skipped bool
	}{
		{"cron run is skipped", store.ScheduledTaskTriggerSchedule, store.ScheduledTaskModeExec, fakeSleepReader{}, true},
		{"manual run is skipped", store.ScheduledTaskTriggerManual, store.ScheduledTaskModeExec, fakeSleepReader{}, true},
		{"sleeping app is not skipped", store.ScheduledTaskTriggerSchedule, store.ScheduledTaskModeExec, fakeSleepReader{sleeping: true}, false},
		{"sleep read error runs as usual", store.ScheduledTaskTriggerSchedule, store.ScheduledTaskModeExec, fakeSleepReader{err: errors.New("db")}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			apps := &fakeAppStore{svc: store.DesiredService{Name: "web", Image: "levelrail/web:1", ExecEnabled: true, Suspended: true}}
			runs := &fakeRunStore{}
			rt := &fakeRuntime{
				inspectState: &docker.ContainerState{ID: "c1", Running: true},
				execReader:   io.NopCloser(strings.NewReader("hello\n")),
			}
			r := newTestRunner(apps, runs, rt, nil)
			r.AppSleep = tc.sleep
			task := testTask()
			task.Mode = tc.mode

			if err := r.RunTrigger(context.Background(), task, Trigger{Kind: tc.trigger}); err != nil {
				t.Fatalf("RunTrigger() error = %v", err)
			}
			if got := rt.gotCmd == nil; got != tc.skipped {
				t.Fatalf("skipped = %v, want %v", got, tc.skipped)
			}
			calls := runs.snapshot()
			if len(calls) != 1 || (calls[0].status == store.ScheduledTaskStatusSkippedStopped) != tc.skipped {
				t.Fatalf("recorded = %+v, want skipped %v", calls, tc.skipped)
			}
		})
	}
}
