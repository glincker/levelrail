package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/cronimport"
)

func TestPreviewCrontabImport(t *testing.T) {
	f := newJobAccessFixture(t)
	root := seedMatrixToken(t, f.db, "root", []string{AbilityRoot})
	call := func(body string) jobAccessCall {
		return jobAccessCall{"preview", http.MethodPost, "/api/v1/apps/web/jobs/import-preview", body}
	}

	rec := f.do(root, call(`{"crontab":"MAILTO=hunter2@example.com\n0 3 * * * /opt/x.sh\n@reboot run -phunter2\n"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var got crontabPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Timezone != "UTC" || len(got.Jobs) != 1 || got.Jobs[0].Command != "/opt/x.sh" || !got.Jobs[0].CheckPath {
		t.Fatalf("got %+v", got)
	}
	if len(got.Skipped) != 1 || got.Skipped[0] != (crontabPreviewSkip{Line: 3, Code: cronimport.CodeReboot}) {
		t.Fatalf("skipped = %+v", got.Skipped)
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Errorf("skipped or environment line echoed: %s", rec.Body.String())
	}
	tasks, err := f.db.ListScheduledTasksForService(context.Background(), "web")
	if err != nil || len(tasks) != 1 {
		t.Errorf("preview wrote jobs: %d tasks, err %v", len(tasks), err)
	}

	for name, body := range map[string]string{
		"bad timezone":   `{"crontab":"@daily a","timezone":"Mars/Base"}`,
		"oversized":      `{"crontab":"` + strings.Repeat("a", 1<<18) + `"}`,
		"too many lines": `{"crontab":"` + strings.Repeat(`@daily a\n`, 1001) + `"}`,
	} {
		rec := f.do(root, call(body))
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: status %d", name, rec.Code)
		}
	}
}

func TestAgentsCannotPreviewCrontabImport(t *testing.T) {
	rt, _, tokens := gateFixture(t, "admin", []string{"dev", "test", "custom"})
	rec := gateDo(rt, http.MethodPost, "/api/v1/apps/web/jobs/import-preview", tokens["agent-root"], `{"crontab":"@daily a"}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), msgAgentNoCrontab) {
		t.Fatalf("agent preview = %d %s", rec.Code, rec.Body.String())
	}
}
