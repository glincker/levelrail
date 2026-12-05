package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestJobChain_OneOffHistoryIsReadable(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedScheduledTaskApp(t, db, "other")
	now := time.Now().UTC()
	if err := db.SaveScheduledTask(t.Context(), store.ScheduledTask{
		ID: "st_one", ServiceName: "web", Command: []string{"echo"}, Schedule: "@yearly",
		Name: oneShotTaskNamePrefix + "jb_x", Mode: store.ScheduledTaskModeFresh, Source: store.ScheduledTaskSourceAPI, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateScheduledTaskRun(t.Context(), store.ScheduledTaskRun{
		ID: "jr_one", TaskID: "st_one", ServiceName: "web", Trigger: "api", Status: store.ScheduledTaskStatusRunning, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"jobs/jb_x/runs", "jobs/st_one/runs", "jobs/jb_x/runs/jr_one", "jobs/st_one/runs/jr_one", "job-runs"} {
		rec := doJobs(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/"+path, "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"one_off_job_id":"jb_x"`) {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
	for _, path := range []string{"jobs/jb_x/runs", "jobs/st_one/runs/jr_one"} {
		if rec := doJobs(t, rt, cookie, http.MethodGet, "/api/v1/apps/other/"+path, ""); rec.Code != http.StatusNotFound {
			t.Fatalf("other app %s = %d, want 404", path, rec.Code)
		}
	}
}

func TestJobChain_CreateRejectsCyclesAndForeignJobs(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedScheduledTaskApp(t, db, "other")
	if _, err := db.ExecContext(t.Context(), `UPDATE desired_services SET exec_enabled = 1`); err != nil {
		t.Fatal(err)
	}
	a := createJob(t, rt, cookie, `{"name":"a","command":["x"],"schedule":"0 3 * * *"}`)
	b := createJob(t, rt, cookie, `{"name":"b","command":["x"],"after_job":"a"}`)
	if b.AfterJob != a.ID || b.AfterJobName != "a" || b.NextRunAt != nil {
		t.Fatalf("b = %+v, want chained after a with no next run", b)
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPut, "/api/v1/apps/web/jobs/a", `{"after_job":"b"}`, http.StatusBadRequest},
		{http.MethodPut, "/api/v1/apps/web/jobs/a", `{"after_job":"a"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/apps/other/jobs", `{"name":"c","command":["x"],"after_job":"` + a.ID + `"}`, http.StatusBadRequest},
		{http.MethodDelete, "/api/v1/apps/web/jobs/a", "", http.StatusConflict},
		{http.MethodPut, "/api/v1/apps/web/jobs/b", `{"after_job":""}`, http.StatusOK},
		{http.MethodDelete, "/api/v1/apps/web/jobs/a", "", http.StatusNoContent},
	} {
		rec := doJobs(t, rt, cookie, c.method, c.path, c.body)
		if rec.Code != c.want {
			t.Fatalf("%s %s %s = %d %s, want %d", c.method, c.path, c.body, rec.Code, rec.Body.String(), c.want)
		}
	}
}

func TestJobChain_SecondOneOffListsTheRunningOne(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "chainsib")
	if _, err := db.ExecContext(t.Context(), `UPDATE desired_services SET exec_enabled = 1`); err != nil {
		t.Fatal(err)
	}
	engine := &fakeOneShotEngine{started: make(chan store.ScheduledTask, 2), finish: make(chan struct{})}
	rt.scheduledTaskRunner = engine
	defer close(engine.finish)
	var first, second oneShotResponse
	for _, out := range []*oneShotResponse{&first, &second} {
		rec := startOneShot(t, rt, cookie, `{"app":"chainsib","spark":{"application":"/job.py"}}`)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
		<-engine.started
	}
	if len(first.OtherRunning) != 0 || len(second.OtherRunning) != 1 || second.OtherRunning[0].ID != first.ID {
		t.Fatalf("other_running = %+v then %+v", first.OtherRunning, second.OtherRunning)
	}
	if first.BackoffLimit != 0 {
		t.Fatalf("spark backoff limit = %d, want 0", first.BackoffLimit)
	}
}
