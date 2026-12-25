package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type sqlEditCall struct{ line, body string }

func runSQLEditCLI(t *testing.T, outcome string, args ...string) (code int, stdout, stderr string, calls []sqlEditCall) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, sqlEditCall{r.Method + " " + r.URL.Path, strings.TrimSpace(string(body))})
		w.Header().Set("Content-Type", "application/json")
		const row = `{"id":"ss_1","name":"old sessions","sql":"delete from sessions","writes":true,"cron":"0 4 * * *","timezone":"UTC","enabled":true}`
		switch {
		case strings.HasSuffix(r.URL.Path, "/run") && outcome == "lost":
			w.WriteHeader(http.StatusBadGateway)
		case strings.HasSuffix(r.URL.Path, "/run"):
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"sr_1","status":"running"}`))
		case strings.HasSuffix(r.URL.Path, "/runs"):
			status := "running"
			if polls++; polls > 1 {
				status = outcome
			}
			_, _ = w.Write([]byte(`[{"id":"sr_2","status":"skipped"},{"id":"sr_1","status":"` + status + `","reason":"why\u001b[31m"}]`))
		case r.URL.Path == "/api/v1/databases":
			_, _ = w.Write([]byte(`[{"name":"main"},{"name":"closed"}]`))
		case strings.Contains(r.URL.Path, "/closed/"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"forbidden"}`))
		case r.Method == http.MethodPatch:
			_, _ = w.Write([]byte(row))
		default:
			_, _ = w.Write([]byte("[" + row + "]"))
		}
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code = run("levelrail-cli", append(append([]string{"databases", "sql-schedules"}, args...), "--api-url", srv.URL), &out, &errOut, func(string) (string, bool) { return "", false })
	return code, out.String(), errOut.String(), calls
}

func TestSQLSchedulesEditCLI(t *testing.T) {
	if code, _, _, calls := runSQLEditCLI(t, "", "edit", "main", "ss_1"); code != exitValidation || len(calls) != 0 {
		t.Errorf("edit without a change = %d, calls %v", code, calls)
	}
	code, out, _, calls := runSQLEditCLI(t, "", "edit", "main", "ss_1", "--cron", "0 4 * * *")
	if code != exitOK || len(calls) != 1 || calls[0] != (sqlEditCall{"PATCH /api/v1/databases/main/sql-schedules/ss_1", `{"cron":"0 4 * * *"}`}) || !strings.Contains(out, "0 4 * * *") {
		t.Errorf("edit = %d %q, calls %v", code, out, calls)
	}
}

func TestSQLSchedulesRunCLI(t *testing.T) {
	if code, _, errOut, calls := runSQLEditCLI(t, "", "run", "main", "ss_1"); code != exitValidation || len(calls) != 1 || !strings.Contains(errOut, "--confirm main") {
		t.Errorf("change without the name = %d %q, calls %v", code, errOut, calls)
	}
	for outcome, want := range map[string]int{"succeeded": exitOK, "unknown": exitDeployFailed} {
		code, out, _, calls := runSQLEditCLI(t, outcome, "run", "main", "ss_1", "--confirm", "main", "--wait", "--poll", "1ms", "--json")
		var got struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != want || got.ID != "sr_1" || got.Status != outcome {
			t.Errorf("%s = %d, %v, output %q", outcome, code, err, out)
		}
		if len(calls) < 2 || calls[1].body != `{"confirm":"main"}` {
			t.Errorf("%s calls = %v", outcome, calls)
		}
	}
	_, out, _, _ := runSQLEditCLI(t, "unknown", "run", "main", "ss_1", "--confirm", "main", "--wait", "--poll", "1ms")
	if !strings.Contains(out, "check the data") || strings.Contains(out, "\x1b") {
		t.Errorf("unclear result = %q", out)
	}
}

// Without a clear answer the change may be under way, so the CLI sends it once and says where to look.
func TestSQLSchedulesRunCLI_LostAnswerIsNotSentAgain(t *testing.T) {
	code, _, errOut, calls := runSQLEditCLI(t, "lost", "run", "main", "ss_1", "--confirm", "main", "--wait")
	sent := 0
	for _, c := range calls {
		if strings.HasPrefix(c.line, "POST ") {
			sent++
		}
	}
	if code != exitAPIError || sent != 1 || !strings.Contains(errOut, "may have started") {
		t.Errorf("code = %d, sent %d, stderr %q", code, sent, errOut)
	}
}

func TestSQLSchedulesListAllCLI(t *testing.T) {
	code, out, errOut, _ := runSQLEditCLI(t, "", "list", "--all", "--json")
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil || code != exitOK || len(rows) != 1 || rows[0]["database"] != "main" || rows[0]["id"] != "ss_1" {
		t.Errorf("list --all = %d, %v, %q", code, err, out)
	}
	if !strings.Contains(errOut, "closed") {
		t.Errorf("the unreadable database is not named: %q", errOut)
	}
}

func TestSQLRunMayHaveStarted(t *testing.T) {
	for status, want := range map[int]bool{400: false, 408: true, 409: false, 500: true, 501: false, 502: true, 503: false, 504: true, 524: true} {
		if got := sqlRunMayHaveStarted(&apiError{StatusCode: status}); got != want {
			t.Errorf("%d = %v, want %v", status, got, want)
		}
	}
}
