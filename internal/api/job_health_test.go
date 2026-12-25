package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/jobhealth"
	"github.com/glincker/levelrail/internal/store"
)

func seedTimingOutJob(t *testing.T, db *store.DB, id, source string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.SaveScheduledTask(ctx, store.ScheduledTask{ID: id, ServiceName: "web", Name: id, Command: []string{"true"},
		Schedule: "0 3 * * *", Enabled: true, TimeoutSeconds: 600, WarnAfterSeconds: 60, Source: source, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("save job: %v", err)
	}
	for i := range 10 {
		status, took := store.ScheduledTaskStatusSuccess, 9*time.Minute
		if i == 9 {
			status, took = store.ScheduledTaskStatusTimeout, 10*time.Minute
		}
		started := now.Add(time.Duration(i-20) * time.Hour)
		ended := started.Add(took)
		if err := db.CreateScheduledTaskRun(ctx, store.ScheduledTaskRun{ID: fmt.Sprintf("%s-%d", id, i), TaskID: id, ServiceName: "web",
			Trigger: store.ScheduledTaskTriggerSchedule, Status: status, StartedAt: started, FinishedAt: &ended,
			DurationMS: took.Milliseconds(), Attempts: 1, Mode: store.ScheduledTaskModeExec}); err != nil {
			t.Fatalf("save run: %v", err)
		}
	}
}

func jobHealthByID(t *testing.T, rt *Router, cookie *http.Cookie) map[string]jobHealthRow {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/jobs/health", ""))
	var out jobHealthResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("health = %d %s", rec.Code, rec.Body.String())
	}
	byID := map[string]jobHealthRow{}
	for _, row := range out.Jobs {
		byID[row.JobID] = row
	}
	return byID
}

func applyJobTune(t *testing.T, rt *Router, cookie *http.Cookie, req jobTuneRequest) jobTuneResult {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/jobs/health/apply", string(body)))
	var out jobTuneResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Results) != 1 {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body.String())
	}
	return out.Results[0]
}

func tuneItem(row jobHealthRow) jobTuneItem {
	return jobTuneItem{App: row.App, JobID: row.JobID, Field: row.Change.Field, From: row.Change.From, To: row.Change.To, PlanHash: row.PlanHash}
}

func TestJobHealthFindsAndAppliesALongerTimeout(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedTimingOutJob(t, db, "report", store.ScheduledTaskSourceAPI)

	row := jobHealthByID(t, rt, cookie)["report"]
	if row.Finding != "timeout_too_short" || row.Change == nil || row.Change.To != "780" || row.PlanHash == "" {
		t.Fatalf("row = %+v change = %+v", row, row.Change)
	}
	before, err := db.GetScheduledTask(context.Background(), "report")
	if err != nil {
		t.Fatal(err)
	}
	item := tuneItem(row)
	if got := applyJobTune(t, rt, cookie, jobTuneRequest{Items: []jobTuneItem{item}, DryRun: true}); got.Status != jobTuneWouldApply {
		t.Fatalf("dry run = %+v", got)
	}
	applied := applyJobTune(t, rt, cookie, jobTuneRequest{Items: []jobTuneItem{item}})
	if applied.Status != jobTuneApplied || applied.UndoHash == "" || applied.RunStarted {
		t.Fatalf("apply = %+v", applied)
	}
	after, err := db.GetScheduledTask(context.Background(), "report")
	if err != nil {
		t.Fatal(err)
	}
	if after.TimeoutSeconds != 780 || after.Schedule != before.Schedule || fmt.Sprint(after.ArmedAt) != fmt.Sprint(before.ArmedAt) {
		t.Fatalf("job after apply = %+v", after)
	}
	if got := applyJobTune(t, rt, cookie, jobTuneRequest{Items: []jobTuneItem{item}}); got.Status != jobTuneChanged {
		t.Fatalf("second apply = %+v", got)
	}
	undo := jobTuneItem{App: "web", JobID: "report", Field: applied.Field, From: applied.To, To: applied.From, PlanHash: applied.UndoHash}
	if got := applyJobTune(t, rt, cookie, jobTuneRequest{Items: []jobTuneItem{undo}}); got.Status != jobTuneApplied {
		t.Fatalf("undo = %+v", got)
	}
}

func TestJobHealthApplyRefusals(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedTimingOutJob(t, db, "declared", store.ScheduledTaskSourceSpec)
	seedTimingOutJob(t, db, "report", store.ScheduledTaskSourceAPI)

	rows := jobHealthByID(t, rt, cookie)
	if d := rows["declared"]; !d.Declared || d.PlanHash != "" || d.Change == nil {
		t.Fatalf("declared row = %+v", d)
	}
	forged := tuneItem(rows["report"])
	forged.To = "86400"
	if got := applyJobTune(t, rt, cookie, jobTuneRequest{Items: []jobTuneItem{forged}}); got.Status != jobTuneChanged {
		t.Fatalf("forged value = %+v", got)
	}

	token := seedMatrixToken(t, db, "nonroot", []string{AbilityRead, AbilityWrite})
	body, err := json.Marshal(jobTuneRequest{Items: []jobTuneItem{tuneItem(rows["report"])}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/jobs/health/apply", string(body), token))
	var out jobTuneResponse
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Results) != 1 || out.Results[0].Status != jobTuneRefused {
		t.Fatalf("token without root = %d %s", rec.Code, rec.Body.String())
	}
	task, err := db.GetScheduledTask(context.Background(), "report")
	if err != nil || task.TimeoutSeconds != 600 {
		t.Fatalf("job was changed: %+v %v", task, err)
	}
}

// lateFailStore stores an update and then fails the next read, as a later write step of the route would.
type lateFailStore struct {
	*store.DB
	fail bool
}

func (s *lateFailStore) UpdateScheduledTaskConfig(ctx context.Context, t store.ScheduledTask, now time.Time) error {
	s.fail = true
	return s.DB.UpdateScheduledTaskConfig(ctx, t, now)
}

func (s *lateFailStore) GetScheduledTask(ctx context.Context, id string) (store.ScheduledTask, error) {
	if s.fail {
		s.fail = false
		return store.ScheduledTask{}, errors.New("read failed")
	}
	return s.DB.GetScheduledTask(ctx, id)
}

func TestJobHealthApplyReportsASavedChangeThatThenFailed(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedTimingOutJob(t, db, "report", store.ScheduledTaskSourceAPI)
	item := tuneItem(jobHealthByID(t, rt, cookie)["report"])
	rt.scheduledTasks = &lateFailStore{DB: db}

	got := applyJobTune(t, rt, cookie, jobTuneRequest{Items: []jobTuneItem{item}})
	if got.Status != jobTuneApplied || got.UndoHash == "" || got.Message == "" {
		t.Fatalf("apply = %+v", got)
	}
}

func TestJobHealthApplyDoesNotStartNextToARunningRun(t *testing.T) {
	runner := newFakeScheduledTaskRunner()
	rt, db := newTestRouterWithScheduledTaskRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	seedTimingOutJob(t, db, "report", store.ScheduledTaskSourceAPI)
	item := tuneItem(jobHealthByID(t, rt, cookie)["report"])
	if err := db.CreateScheduledTaskRun(context.Background(), store.ScheduledTaskRun{ID: "live", TaskID: "report", ServiceName: "web",
		Trigger: store.ScheduledTaskTriggerSchedule, Status: store.ScheduledTaskStatusRunning, StartedAt: time.Now().UTC(), Mode: store.ScheduledTaskModeExec}); err != nil {
		t.Fatal(err)
	}

	got := applyJobTune(t, rt, cookie, jobTuneRequest{Items: []jobTuneItem{item}, Run: true})
	if got.Status != jobTuneApplied || got.RunStarted || got.Message != "changed, not started: a run is in progress" {
		t.Fatalf("apply = %+v", got)
	}
}

func TestJobHealthAttentionReasonIsCached(t *testing.T) {
	rt, db := newTestRouter(t)
	seedScheduledTaskApp(t, db, "web")
	seedTimingOutJob(t, db, "report", store.ScheduledTaskSourceAPI)
	ctx := context.Background()
	task, err := db.GetScheduledTask(ctx, "report")
	if err != nil {
		t.Fatal(err)
	}
	reason := func() string {
		detail := ""
		rt.addJobHealthReason(ctx, task, &detail, map[string]string{})
		return detail
	}
	first := reason()
	// A memory kill would change the finding, so an unchanged text shows the cached one.
	ended := time.Now().UTC()
	if err := db.CreateScheduledTaskRun(ctx, store.ScheduledTaskRun{ID: "kill", TaskID: "report", ServiceName: "web",
		Trigger: store.ScheduledTaskTriggerSchedule, Status: store.ScheduledTaskStatusFailed, StartedAt: ended, FinishedAt: &ended,
		Message: jobhealth.KillMessage("container was killed for exceeding its memory limit", 1<<20), Attempts: 1, Mode: store.ScheduledTaskModeFresh}); err != nil {
		t.Fatal(err)
	}
	if first == "" || reason() != first {
		t.Fatalf("reason = %q then %q", first, reason())
	}
}
