package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_NodesProvisionsList(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]nodeProvisionResource{{ID: "npv_1", Provider: "hetzner", Name: "web-1", Status: "ready"}})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "provisions", "list", "--api-url", srv.URL})
	if gotPath != "/api/v1/node-provisions" {
		t.Errorf("path = %q, want /api/v1/node-provisions", gotPath)
	}
	if !strings.Contains(stdout, "npv_1") || !strings.Contains(stdout, "ready") {
		t.Errorf("stdout = %q, want the provision row", stdout)
	}
}

func TestRun_NodesProvisionsShow(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(nodeProvisionResource{ID: "npv_1", Provider: "hetzner", Name: "web-1", Status: "enrolling"})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "provisions", "show", "npv_1", "--api-url", srv.URL})
	if gotPath != "/api/v1/node-provisions/npv_1" {
		t.Errorf("path = %q, want /api/v1/node-provisions/npv_1", gotPath)
	}
	if !strings.Contains(stdout, "enrolling") {
		t.Errorf("stdout = %q, want the status", stdout)
	}
}

func TestRun_NodesProvisionsShow_APIError(t *testing.T) {
	srv := newJSONErrorServer(t, http.StatusNotFound, `{"error":"node provision not found"}`)
	stderr := runCLIExpectAPIError(t, []string{"nodes", "provisions", "show", "missing", "--api-url", srv.URL})
	if !strings.Contains(stderr, "node provision not found") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestRun_NodesProvisions_Help(t *testing.T) {
	stdout, _ := runCLIExpectOK(t, []string{"nodes", "provisions", "-h"})
	if !strings.Contains(stdout, "nodes provisions") {
		t.Errorf("stdout = %q, want usage text", stdout)
	}
}

func TestRun_NodesProvisionsDestroy(t *testing.T) {
	var gotMethod, gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(nodeProvisionResource{ID: "npv_1", Status: "destroyed"})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "provisions", "destroy", "npv_1", "--yes", "--force", "--api-url", srv.URL})
	if gotMethod != http.MethodDelete || gotPath != "/api/v1/node-provisions/npv_1" || gotQuery != "force=true" {
		t.Errorf("request = %s %s?%s", gotMethod, gotPath, gotQuery)
	}
	if !strings.Contains(stdout, "destroyed") {
		t.Errorf("stdout = %q, want the destroyed status", stdout)
	}
}

func TestRun_NodesProvisionsDestroyNamesTheServerAndTheOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, answer, status, want string
		code, deletes              int
	}{
		{name: "gone", answer: "y\n", status: "destroyed", want: "gone: the hetzner server web-1", deletes: 1},
		{name: "still being removed", answer: "y\n", status: "destroying", want: "still being removed: the hetzner server web-1", code: exitAPIError, deletes: 1},
		{name: "declined", answer: "n\n", want: "aborted", code: exitUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deletes := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				p := nodeProvisionResource{ID: "npv_1", Provider: "hetzner", Name: "web-1", Region: "fsn1", ServerID: "srv-1", Status: "ready"}
				if r.Method == http.MethodDelete {
					deletes++
					p.Status = tc.status
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(p)
			}))
			defer srv.Close()
			var out, errBuf bytes.Buffer
			code := runNodesProvisionsDestroy("levelrail-cli-test", []string{"npv_1", "--api-url", srv.URL}, strings.NewReader(tc.answer), true, &out, &errBuf, envMap())
			stderr := errBuf.String()
			named, asked := strings.Index(stderr, "hetzner server web-1 (id srv-1, region fsn1)"), strings.Index(stderr, "[y/N]")
			if code != tc.code || deletes != tc.deletes || named < 0 || named > asked || !strings.Contains(stderr, tc.want) {
				t.Fatalf("exit = %d, %d deletes, stderr %s", code, deletes, stderr)
			}
		})
	}
}
