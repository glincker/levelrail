package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func databaseAskServer(t *testing.T, answer string, reqs *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*reqs = append(*reqs, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, answer)
			return
		}
		_, _ = io.WriteString(w, `{"enabled":true,"database_enabled":true,"configured":true,"supported":true,"sends":["table_names","question"]}`)
	}))
}

func TestRun_DatabasesAsk(t *testing.T) {
	var reqs []string
	srv := databaseAskServer(t, `{"reason":"run","sql":"select 1"}`, &reqs)
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"databases", "ask", "main", "how many users", "--api-url", srv.URL})
	if strings.TrimSpace(out) != "select 1" {
		t.Errorf("output = %q", out)
	}
	if len(reqs) != 1 || reqs[0] != `POST /api/v1/databases/main/ask {"question":"how many users"}` {
		t.Errorf("requests = %v", reqs)
	}
	out, _ = runCLIExpectOK(t, []string{"databases", "ask", "status", "main", "--api-url", srv.URL})
	if !strings.Contains(out, "table names, question") {
		t.Errorf("status output = %q", out)
	}
	runCLIExpectOK(t, []string{"databases", "ask", "disable", "main", "--api-url", srv.URL})
	if got := reqs[len(reqs)-1]; got != `PUT /api/v1/databases/main/ask {"enabled":false}` {
		t.Errorf("disable request = %q", got)
	}
}

func TestRun_DatabasesAsk_RefusalFails(t *testing.T) {
	var reqs []string
	srv := databaseAskServer(t, `{"reason":"refused","message":"reply was discarded"}`, &reqs)
	defer srv.Close()

	var stdout, stderr strings.Builder
	code := run("levelrail-cli", []string{"databases", "ask", "main", "drop it", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if code == exitOK || !strings.Contains(stderr.String(), "reply was discarded") {
		t.Errorf("code = %d, stderr = %q", code, stderr.String())
	}
}
