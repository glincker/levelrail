package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func newCaptureServer(t *testing.T, body string, query *url.Values, sent *[]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*query = r.URL.Query()
		*sent, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_ClustersDeploy_ResourceRequests(t *testing.T) {
	var query url.Values
	var sent []byte
	srv := newCaptureServer(t, `{}`, &query, &sent)

	runCLIExpectOK(t, []string{"clusters", "deploy", "c1", "--app", "web", "--image", "nginx", "--port", "80", "--cpu-request", "100m", "--memory-request", "128Mi", "--api-url", srv.URL})

	var got map[string]any
	if err := json.Unmarshal(sent, &got); err != nil {
		t.Fatalf("body %q: %v", sent, err)
	}
	if got["cpu_request"] != "100m" || got["memory_request"] != "128Mi" {
		t.Errorf("body = %s, want both requests", sent)
	}
}

func TestRun_AppsList_AnyTag(t *testing.T) {
	var query url.Values
	var sent []byte
	srv := newCaptureServer(t, `[]`, &query, &sent)

	for _, extra := range [][]string{nil, {"--max-items", "5"}} {
		runCLIExpectOK(t, append([]string{"apps", "list", "--tag", "a", "--tag", "b", "--any-tag", "--api-url", srv.URL}, extra...))
		if query.Get("tag_match") != "any" || len(query["tag"]) != 2 {
			t.Errorf("query = %v, want both tags and tag_match=any", query)
		}
	}
}

func TestRun_AuditLog_PathUnder(t *testing.T) {
	var query url.Values
	var sent []byte
	srv := newCaptureServer(t, `[]`, &query, &sent)

	for _, extra := range [][]string{nil, {"--format", "csv"}} {
		runCLIExpectOK(t, append([]string{"audit-log", "--path-under", "/api/v1/apps/web", "--api-url", srv.URL}, extra...))
		if query.Get("path_under") != "/api/v1/apps/web" {
			t.Errorf("args %v: query = %v, want path_under", extra, query)
		}
	}
}
