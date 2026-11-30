package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_ClustersWorkloadsTableAndJSON(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"workloads":[{"name":"web","namespace":"shop","image":"nginx:1","extra_containers":1,"ready_replicas":2,"desired_replicas":3}],"truncated":true,"continue":"tok2"}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"clusters", "workloads", "lab", "--namespace", "shop", "--limit", "5", "--continue", "tok1", "--api-url", srv.URL})
	if gotPath != "/api/v1/clusters/lab/workloads" || gotQuery != "continue=tok1&limit=5&namespace=shop" {
		t.Errorf("request = %s?%s", gotPath, gotQuery)
	}
	for _, want := range []string{"NAMESPACE", "IMAGE", "READY", "shop", "web", "nginx:1 (+1)", "2/3", `--namespace shop --continue "tok2"`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}

	stdout, _ = runCLIExpectOK(t, []string{"clusters", "workloads", "lab", "--json", "--api-url", srv.URL})
	var page struct {
		Workloads []map[string]any `json:"workloads"`
		Truncated bool             `json:"truncated"`
		Continue  string           `json:"continue"`
	}
	if err := json.Unmarshal([]byte(stdout), &page); err != nil || !page.Truncated || page.Continue != "tok2" || page.Workloads[0]["desired_replicas"] != float64(3) {
		t.Fatalf("json = %q %v", stdout, err)
	}
	if gotQuery != "" {
		t.Errorf("query without flags = %q", gotQuery)
	}
}
