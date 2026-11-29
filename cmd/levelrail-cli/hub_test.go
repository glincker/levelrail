package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const hubJSON = `{"runs":[
{"kind":"deploy","id":"dep_1234567890abcdef","app":"web","status":"ready","duration_ms":42000,"stages":[{"key":"build","name":"build","status":"succeeded","duration_ms":1,"cache":{"state":"hit"},"node":{"id":"n1"}}]},
{"kind":"pipeline","id":"run1","app":"api","name":"ci","status":"failed","duration_ms":5000,"stages":[]}],
"nodes":[{"id":"n1","name":"builder-1","kind":"node","status":"online","slots_used":1,"slots_total":2,"waiting":0,"pressure":"low","drivers":["buildkit"],"picked":true}],
"limit":20}`

func TestRun_Hub_TableAndQuery(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/api/v1/hub" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(hubJSON))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"hub", "--app", "web", "--status", "failed", "--limit", "5", "--api-url", srv.URL})
	for _, want := range []string{"deploy", "web", "dep_12345678", "ready", "1/1", "n1", "ci run1", "builder-1 *", "buildkit"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	for _, want := range []string{"app=web", "status=failed", "limit=5"} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q missing %q", gotQuery, want)
		}
	}
}

func TestRun_Hub_JSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(hubJSON))
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"hub", "--json", "--api-url", srv.URL})
	if !strings.Contains(stdout, `"kind": "pipeline"`) && !strings.Contains(stdout, `"kind":"pipeline"`) {
		t.Errorf("json output missing run kind:\n%s", stdout)
	}
}
