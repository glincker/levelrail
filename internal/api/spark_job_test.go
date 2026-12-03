package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// TestSparkPreset_JobAndOneShotUseLiveSettingsAndRejectBadInput drives both
// handlers: the preset forces fresh mode and takes memory and timeout from the
// runtime settings, and a bad master or log dir is a 400.
func TestSparkPreset_JobAndOneShotUseLiveSettingsAndRejectBadInput(t *testing.T) {
	t.Setenv("APP_JOBS_SPARK_MEMORY_LIMIT_MB", "768")
	t.Setenv("APP_JOBS_SPARK_TIMEOUT_SECONDS", "900")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	eng := &fakeOneShotEngine{started: make(chan store.ScheduledTask, 4), finish: make(chan struct{})}
	rt.scheduledTaskRunner = eng

	post := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
		return rec
	}

	rec := post("/api/v1/apps/web/jobs", `{"name":"wc","schedule":"0 3 * * *","enabled":true,"spark":{"application":"/opt/spark/work-dir/wc.py"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create job status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got scheduledTaskResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != store.ScheduledTaskModeFresh || got.MemoryLimitMB != 768 || got.TimeoutSeconds != 900 {
		t.Fatalf("job = mode %q mem %d timeout %d, want fresh 768 900", got.Mode, got.MemoryLimitMB, got.TimeoutSeconds)
	}
	if len(got.Command) == 0 || !strings.Contains(strings.Join(got.Command, " "), "spark-submit") {
		t.Fatalf("command = %v, want a spark-submit line", got.Command)
	}

	for name, spark := range map[string]string{
		"bad master":  `{"application":"/a.py","master":"spark://evil:7077"}`,
		"bad log dir": `{"application":"/a.py","log_dir":"/opt/../etc"}`,
	} {
		if rec := post("/api/v1/apps/web/jobs", `{"schedule":"0 3 * * *","enabled":true,"spark":`+spark+`}`); rec.Code != http.StatusBadRequest {
			t.Errorf("job %s: status = %d, want 400", name, rec.Code)
		}
		if rec := startOneShot(t, rt, cookie, `{"app":"web","spark":`+spark+`}`); rec.Code != http.StatusBadRequest {
			t.Errorf("one-shot %s: status = %d, want 400", name, rec.Code)
		}
	}

	rec = startOneShot(t, rt, cookie, `{"app":"web","backoff_limit":0,"spark":{"application":"/opt/spark/work-dir/wc.py"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("one-shot status = %d, body = %s", rec.Code, rec.Body.String())
	}
	task := <-eng.started
	if task.Mode != store.ScheduledTaskModeFresh || task.MemoryLimitMB != 768 || task.TimeoutSeconds != 900 {
		t.Fatalf("one-shot task = mode %q mem %d timeout %d, want fresh 768 900", task.Mode, task.MemoryLimitMB, task.TimeoutSeconds)
	}
	close(eng.finish)
}
