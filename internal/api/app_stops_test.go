package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cleanstop"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// stopRuntime is a running container whose main process has no signal handler. Saved options recreate it.
type stopRuntime struct {
	docker.Runtime
	db *store.DB
}

func (s stopRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	svc, err := s.db.GetDesiredService(ctx, "web")
	if err != nil {
		return nil, err
	}
	id := "old"
	if svc.Runtime != nil {
		id = "new"
	}
	return &docker.ContainerState{ID: id, Name: name, Running: true}, nil
}

func (stopRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	out := "/app\x00"
	if strings.HasSuffix(cmd[len(cmd)-1], "status") {
		out = "SigCgt:\t0000000000000000\n"
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func seedForcedStops(t *testing.T, rt *Router, db *store.DB) appStopsResource {
	t.Helper()
	ctx := context.Background()
	rt.execRuntime = func(string) (docker.Runtime, error) { return stopRuntime{db: db}, nil }
	saveWeb(t, db, func(svc *store.DesiredService) { svc.ExecEnabled = true })
	stop := cleanstop.Stop{App: "web", Container: "web-0", At: time.Now().Add(-time.Hour), Forced: true, Seconds: 10, Wait: 10}
	if err := db.AddAppEvent(ctx, stop.Event()); err != nil {
		t.Fatal(err)
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := rt.stopDetail(ctx, *svc, true)
	if err != nil || plan.Fix == nil || plan.Fix.Field != cleanstop.FieldInit {
		t.Fatalf("plan = %+v %v", plan, err)
	}
	return plan
}

func stopFixBody(t *testing.T, plan appStopsResource) string {
	t.Helper()
	b, err := json.Marshal(appStopsFixRequest{Revision: plan.Revision, Field: plan.Fix.Field, To: plan.Fix.To})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFixStopsRefusedBeforeSaving(t *testing.T) {
	for _, tc := range []struct {
		name      string
		protected bool
		lock      bool
		dirty     bool
		want      int
	}{
		{"protected environment", true, false, false, http.StatusConflict},
		{"locked app", false, true, false, http.StatusLocked},
		{"other changes waiting", false, false, true, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := newEnvRestartRouter(t, tc.protected, tc.dirty)
			plan := seedForcedStops(t, rt, db)
			if tc.lock {
				if err := db.SetAppProtection(context.Background(), "web", "frozen", "test"); err != nil {
					t.Fatal(err)
				}
			}
			rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/stops/fix", stopFixBody(t, plan)))
			if rec.Code != tc.want {
				t.Fatalf("fix = %d %s, want %d", rec.Code, rec.Body, tc.want)
			}
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil || svc.Runtime != nil {
				t.Fatalf("saved despite the refusal: %+v %v", svc.Runtime, err)
			}
		})
	}
}

func TestFixStopsPutsOldValueBackWhenStillKilled(t *testing.T) {
	old := stopCheckPoll
	stopCheckPoll = 10 * time.Millisecond
	t.Cleanup(func() { stopCheckPoll = old })
	rt, db, cookie := newEnvRestartRouter(t, false, false)
	plan := seedForcedStops(t, rt, db)
	ctx := context.Background()
	before, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	checked := stopContainerName(*before)

	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/stops/fix", stopFixBody(t, plan)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("fix = %d %s", rec.Code, rec.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	stopped := false
	for {
		check := rt.stopFixes.get("web")
		if check.Status != stopCheckRunning {
			if check.Status != stopCheckPutBack {
				t.Fatalf("check = %+v, want the old value put back", check)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("check did not finish")
		}
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if !stopped && svc.RestartNonce != before.RestartNonce {
			stopped = true
			still := cleanstop.Stop{App: "web", Container: checked, At: time.Now(), Forced: true, Seconds: 10, Wait: 10}
			if err := db.AddAppEvent(ctx, still.Event()); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	after, err := db.GetDesiredService(ctx, "web")
	if err != nil || after.Runtime != nil {
		t.Fatalf("runtime = %+v %v, want the old value", after.Runtime, err)
	}
}

func TestForcedStopOfMatchesTheExitByTime(t *testing.T) {
	rt, db, _ := newEnvRestartRouter(t, false, false)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour)
	stop := cleanstop.Stop{App: "web", Container: "web-0", At: at, Forced: true, Seconds: 10, Wait: 10}
	if err := db.AddAppEvent(ctx, stop.Event()); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		finished time.Time
		want     bool
	}{
		"same exit":              {at.Add(-time.Second), true},
		"later memory kill":      {at.Add(30 * time.Minute), false},
		"exit time not reported": {time.Time{}, false},
	} {
		if got := rt.forcedStopOf(ctx, "web", "web-0", tc.finished); got != tc.want {
			t.Errorf("%s: forced = %v, want %v", name, got, tc.want)
		}
	}
}
