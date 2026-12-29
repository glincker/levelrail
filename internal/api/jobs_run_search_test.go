package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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

func TestJobRerunPassesVariablesAndAuditsNamesOnly(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	ctx := t.Context()
	now := time.Now().UTC()
	if err := db.SaveScheduledTask(ctx, store.ScheduledTask{
		ID: "sct_env", ServiceName: "web", Command: []string{"backup"}, Schedule: "0 3 * * *", Name: "env",
		Mode: store.ScheduledTaskModeFresh, Source: store.ScheduledTaskSourceAPI, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateScheduledTaskRun(ctx, store.ScheduledTaskRun{
		ID: "run_env", TaskID: "sct_env", ServiceName: "web", Trigger: store.ScheduledTaskTriggerManual,
		Status: store.ScheduledTaskStatusFailed, StartedAt: now, Mode: store.ScheduledTaskModeFresh,
	}); err != nil {
		t.Fatal(err)
	}
	eng := &fakeOneShotEngine{started: make(chan store.ScheduledTask, 1), finish: make(chan struct{})}
	rt.scheduledTaskRunner = eng
	defer close(eng.finish)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/jobs/sct_env/runs/run_env/rerun",
		`{"env":{"MODE":"dry-value"}}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rerun status = %d, body = %s", rec.Code, rec.Body.String())
	}
	select {
	case task := <-eng.started:
		if task.ExtraEnv["MODE"] != "dry-value" {
			t.Fatalf("env = %v", task.ExtraEnv)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("rerun did not start")
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if strings.Contains(e.Detail, "dry-value") {
			t.Fatalf("audit holds a value: %q", e.Detail)
		}
		found = found || strings.Contains(e.Detail, "env=MODE")
	}
	if !found {
		t.Fatalf("audit has no variable names: %+v", entries)
	}
}
