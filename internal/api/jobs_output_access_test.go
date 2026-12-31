package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// jobOutputReadRoutes answer at the read tier but carry job output only for read_sensitive callers.
var jobOutputReadRoutes = []string{
	"GET /api/v1/jobs/runs/{id}",
	"GET /api/v1/apps/{name}/jobs/{id}",
	"GET /api/v1/apps/{name}/jobs",
	"GET /api/v1/apps/{name}/jobs/{id}/runs/{run}",
}

func seedJobWithOutput(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := t.Context()
	seedScheduledTaskApp(t, db, "web")
	now := time.Now().UTC()
	for _, task := range []store.ScheduledTask{
		{ID: "sct_os", ServiceName: "web", Command: []string{"env"}, Schedule: "@yearly", Name: "oneshot-jb_out",
			Mode: store.ScheduledTaskModeFresh, Source: store.ScheduledTaskSourceAPI, CreatedAt: now, UpdatedAt: now},
		{ID: "sct_job", ServiceName: "web", Command: []string{"env"}, Schedule: "0 3 * * *", Name: "nightly", Enabled: true,
			Mode: store.ScheduledTaskModeFresh, Source: store.ScheduledTaskSourceAPI, CreatedAt: now, UpdatedAt: now},
	} {
		if err := db.SaveScheduledTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	code := 0
	for _, id := range []string{"sct_os", "sct_job"} {
		run := store.ScheduledTaskRun{
			ID: "run_" + id, TaskID: id, ServiceName: "web", Trigger: store.ScheduledTaskTriggerAPI,
			Status: store.ScheduledTaskStatusSuccess, StartedAt: now, FinishedAt: &now, ExitCode: &code, Mode: store.ScheduledTaskModeFresh,
		}
		if err := db.CreateScheduledTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		run.Output = "printed-value"
		if err := db.FinishScheduledTaskRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RecordScheduledTaskRun(ctx, "sct_job", now, store.ScheduledTaskStatusSuccess, "printed-value"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveOneShotJob(ctx, store.OneShotJob{
		ID: "jb_out", App: "web", TaskID: "sct_os", State: "Succeeded", Completions: 1, Parallelism: 1, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAuthzMatrix_JobOutputNeedsReadSensitive(t *testing.T) {
	registered := map[string]bool{}
	for _, r := range loadMatrixRoutes(t) {
		registered[r.key()] = true
	}
	for _, key := range jobOutputReadRoutes {
		if !registered[key] {
			t.Errorf("%s is not registered in a routes*.go file", key)
		}
	}
	rt, db := newTestRouter(t)
	seedJobWithOutput(t, db)
	paths := []string{
		"/api/v1/jobs/runs/jb_out",
		"/api/v1/apps/web/jobs/sct_job",
		"/api/v1/apps/web/jobs",
		"/api/v1/apps/web/jobs/sct_job/runs/run_sct_job",
	}
	get := func(tok, path string) string {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		bearer(tok)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d: %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	for _, p := range paths {
		body := get(reader, p)
		if strings.Contains(body, "printed-value") || !strings.Contains(body, "_withheld\":true") {
			t.Errorf("read tier GET %s must withhold output and say so: %s", p, body)
		}
		if p != paths[0] && p != paths[3] && (strings.Contains(body, `"command":["env"]`) || !strings.Contains(body, `"command_withheld":true`)) {
			t.Errorf("read tier GET %s must withhold the command and say so: %s", p, body)
		}
	}
	var oneShot oneShotResponse
	if err := json.Unmarshal([]byte(get(reader, paths[0])), &oneShot); err != nil {
		t.Fatal(err)
	}
	if oneShot.ExitCode == nil || oneShot.RunStatus != store.ScheduledTaskStatusSuccess {
		t.Errorf("read tier must still see status and exit code: %+v", oneShot)
	}

	sensitive := seedMatrixToken(t, db, "sensitive", []string{AbilityRead, AbilityReadSensitive})
	for _, p := range paths {
		body := get(sensitive, p)
		if !strings.Contains(body, "printed-value") || strings.Contains(body, "_withheld") {
			t.Errorf("read_sensitive GET %s must carry the output: %s", p, body)
		}
	}
}

func TestJobRoutes_ReadTierNeverSeesHTTPBodyOrComposeCommand(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", composeScheduleStack, http.StatusOK)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/services/web/schedules",
		`{"name":"report","command":["report","--key=cmd-value"],"schedule":"@hourly"}`, http.StatusCreated)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack-web/jobs",
		`{"name":"ping","mode":"http","http":{"path":"/hook","body":"body-value"},"schedule":"@hourly"}`, http.StatusCreated)

	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	for _, path := range []string{"/api/v1/apps/stack-web/jobs", "/api/v1/apps/stack-web/jobs/ping", "/api/v1/apps/stack/compose/schedules"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		bearer(reader)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || strings.Contains(body, "cmd-value") || strings.Contains(body, "body-value") || !strings.Contains(body, "_withheld\":true") {
			t.Errorf("read tier GET %s -> %d %s", path, rec.Code, body)
		}
	}
}

func TestIdempotency_RunNowWithholdsSensitiveFields(t *testing.T) {
	for name, runner := range map[string]ScheduledTaskRunner{"runner": newFakeScheduledTaskRunner(), "starter": &fakeJobStarter{}} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouterWithScheduledTaskRunner(t, runner)
			seedJobWithOutput(t, db)
			// The route gate is skipped: only the handler decides what the body and the stored copy carry.
			run := func(tok string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/jobs/sct_job/run", nil)
				req.SetPathValue("name", "web")
				req.SetPathValue("id", "sct_job")
				req.Header.Set(headerIdempotencyKey, "run-1")
				bearer(tok)(req)
				rec := httptest.NewRecorder()
				rt.idempotent(rt.handleRunScheduledTaskNow)(rec, req)
				return rec
			}

			writer := seedMatrixToken(t, db, "writer", []string{AbilityWrite})
			first := run(writer)
			assertReplayed(t, first, run(writer), http.StatusAccepted)
			body := first.Body.String()
			if strings.Contains(body, "printed-value") || strings.Contains(body, `"command":["env"]`) || !strings.Contains(body, `"command_withheld":true`) {
				t.Errorf("run-now must withhold the command and output and say so: %s", body)
			}

			sensitive := run(seedMatrixToken(t, db, "sensitive", []string{AbilityWrite, AbilityReadSensitive}))
			body = sensitive.Body.String()
			if sensitive.Code != http.StatusAccepted || !strings.Contains(body, "printed-value") || strings.Contains(body, "_withheld") {
				t.Errorf("read_sensitive run-now = %d, must carry the output: %s", sensitive.Code, body)
			}
		})
	}
}

func TestJobWrites_WithholdSensitiveFields(t *testing.T) {
	rt, db := newTestRouter(t)
	seedJobWithOutput(t, db)
	// The route gate is skipped: only the handler decides what the reply carries.
	send := func(h http.HandlerFunc, method, path, tok, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.SetPathValue("name", "web")
		req.SetPathValue("id", "sct_job")
		bearer(tok)(req)
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	replies := func(caller, tok string) (created, updated string) {
		created = send(rt.handleCreateScheduledTask, http.MethodPost, "/api/v1/apps/web/jobs", tok,
			`{"name":"by-`+caller+`","command":["env"],"schedule":"0 3 * * *"}`, http.StatusCreated)
		updated = send(rt.handleUpdateScheduledTask, http.MethodPut, "/api/v1/apps/web/jobs/sct_job", tok,
			`{"schedule":"0 4 * * *"}`, http.StatusOK)
		return created, updated
	}

	created, updated := replies("writer", seedMatrixToken(t, db, "writer", []string{AbilityWrite}))
	for _, body := range []string{created, updated} {
		if strings.Contains(body, "printed-value") || strings.Contains(body, `"command":["env"]`) || !strings.Contains(body, `"command_withheld":true`) {
			t.Errorf("reply must withhold the command and output and say so: %s", body)
		}
	}
	stored, err := db.GetScheduledTask(t.Context(), "sct_job")
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Command) != 1 || stored.Command[0] != "env" || stored.Schedule != "0 4 * * *" {
		t.Errorf("a withheld update must keep the stored command: %+v", stored)
	}

	created, updated = replies("sensitive", seedMatrixToken(t, db, "sensitive", []string{AbilityWrite, AbilityReadSensitive}))
	for _, body := range []string{created, updated} {
		if !strings.Contains(body, `"command":["env"]`) || strings.Contains(body, "_withheld") {
			t.Errorf("read_sensitive reply must carry the command: %s", body)
		}
	}
	if !strings.Contains(updated, "printed-value") {
		t.Errorf("read_sensitive update must carry the output: %s", updated)
	}
}
