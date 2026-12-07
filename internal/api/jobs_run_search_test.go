package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestJobRuns_SearchByStatusAndTextThenRerunWithOverride(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	ctx := t.Context()
	now := time.Now().UTC()
	if err := db.SaveScheduledTask(ctx, store.ScheduledTask{
		ID: "sct_nightly", ServiceName: "web", Command: []string{"backup", "--full"}, Schedule: "0 3 * * *", Name: "nightly",
		Mode: store.ScheduledTaskModeFresh, Source: store.ScheduledTaskSourceAPI, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	add := func(id, status, out string, age time.Duration) {
		run := store.ScheduledTaskRun{
			ID: id, TaskID: "sct_nightly", ServiceName: "web", Trigger: store.ScheduledTaskTriggerManual,
			Status: status, StartedAt: now.Add(-age), Mode: store.ScheduledTaskModeFresh,
		}
		if err := db.CreateScheduledTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		run.Output = out
		if err := db.FinishScheduledTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	add("run_a", store.ScheduledTaskStatusFailed, "disk full", time.Hour)
	add("run_b", store.ScheduledTaskStatusFailed, "timeout", 2*time.Hour)
	add("run_c", store.ScheduledTaskStatusSuccess, "disk ok", 10*24*time.Hour)

	ids := func(query string) []string {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/jobs/sct_nightly/runs"+query, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", query, rec.Code, rec.Body.String())
		}
		var runs []scheduledTaskRunResource
		if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range runs {
			out = append(out, r.ID)
		}
		slices.Sort(out)
		return out
	}
	if got := ids("?status=failed&grep=DISK"); !slices.Equal(got, []string{"run_a"}) {
		t.Fatalf("status+grep = %v, want [run_a]", got)
	}
	if got := ids("?since=7d"); !slices.Equal(got, []string{"run_a", "run_b"}) {
		t.Fatalf("since = %v, want [run_a run_b]", got)
	}

	eng := &fakeOneShotEngine{started: make(chan store.ScheduledTask, 2), finish: make(chan struct{})}
	rt.scheduledTaskRunner = eng
	defer close(eng.finish)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/jobs/sct_nightly/runs/run_a/rerun", `{"command":["backup","--dry"]}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rerun status = %d, body = %s", rec.Code, rec.Body.String())
	}
	select {
	case task := <-eng.started:
		if want := []string{"backup", "--dry"}; !slices.Equal(task.Command, want) {
			t.Fatalf("rerun command = %v, want %v", task.Command, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("rerun did not start a one-shot attempt")
	}
	orig, err := db.GetScheduledTask(ctx, "sct_nightly")
	if err != nil || !slices.Equal(orig.Command, []string{"backup", "--full"}) {
		t.Fatalf("job changed: %v %v", orig.Command, err)
	}
}
