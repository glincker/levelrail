package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRun_NodesList(t *testing.T) {
	var gotPath string
	nodes := []nodeResource{
		{ID: "nd_1", Name: "web-1", Address: "10.0.0.1", Status: "ready", Schedulable: true, CreatedAt: time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/nodes" {
			gotPath = r.URL.Path
			_ = json.NewEncoder(w).Encode(nodes)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL})
	if gotPath != "/api/v1/nodes" {
		t.Errorf("path = %q, want /api/v1/nodes", gotPath)
	}
	if !strings.Contains(stdout, "nd_1") || !strings.Contains(stdout, "web-1") {
		t.Errorf("stdout = %q, want the node listed", stdout)
	}
}

func TestRun_NodesList_LimitOffsetAndQueryFlags(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]nodeResource{})
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL, "--limit", "10", "--offset", "5", "--q", "web"})
	if gotQuery != "limit=10&offset=5&q=web" {
		t.Errorf("query = %q, want limit, offset and q forwarded", gotQuery)
	}
}

func TestRun_NodesList_NoFlagsOmitsQueryString(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]nodeResource{})
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL})
	if gotQuery != "" {
		t.Errorf("query = %q, want empty when no flags are set", gotQuery)
	}
}

func TestRun_NodesList_Empty(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []nodeResource{})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL})
	if !strings.Contains(stdout, "no nodes") {
		t.Errorf("stdout = %q, want the empty-list message", stdout)
	}
}

func TestRun_NodesList_JSON(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []nodeResource{
		{ID: "nd_1", Name: "web-1", Status: "ready", CreatedAt: time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL, "--json"})
	if !strings.Contains(stdout, `"id": "nd_1"`) {
		t.Errorf("stdout = %q, want the node as JSON", stdout)
	}
}

func TestRun_NodesList_APIError(t *testing.T) {
	srv := newJSONErrorServer(t, http.StatusInternalServerError, `{"error":"internal error"}`)

	stderr := runCLIExpectAPIError(t, []string{"nodes", "list", "--api-url", srv.URL})
	if !strings.Contains(stderr, "internal error") {
		t.Errorf("stderr = %q, want the server's error message", stderr)
	}
}

func TestRun_NodesList_Help(t *testing.T) {
	_, stderr := runCLIExpectOK(t, []string{"nodes", "list", "-h"})
	if !strings.Contains(stderr, "nodes list") {
		t.Errorf("stderr = %q, want usage text", stderr)
	}
}

func TestPrintNodesTable_NeverConnectedHint(t *testing.T) {
	tests := []struct {
		name     string
		node     nodeResource
		wantCol  string
		wantHint bool
	}{
		{"healthy", nodeResource{ID: "a", Name: "n1", Status: "online"}, "online", false},
		{"plain pending", nodeResource{ID: "b", Name: "n2", Status: "pending"}, "pending", false},
		{"stuck pending", nodeResource{ID: "c", Name: "n3", Status: "pending", StatusReason: "enrolled_never_connected"}, "pending (never connected)", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			printNodesTable(&buf, "lr", []nodeResource{tt.node})
			out := buf.String()
			if !strings.Contains(out, tt.wantCol) {
				t.Errorf("table missing %q:\n%s", tt.wantCol, out)
			}
			var one bytes.Buffer
			printNodeHuman(&one, "lr", tt.node)
			for _, got := range []string{out, one.String()} {
				if has := strings.Contains(got, "lr nodes reenroll-token "+tt.node.ID); has != tt.wantHint {
					t.Errorf("hint present = %v, want %v:\n%s", has, tt.wantHint, got)
				}
			}
		})
	}
}

func TestRun_NodesList_MergesLocalNode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/deploy-targets" {
			_, _ = w.Write([]byte(`[{"kind":"local","label":"local","nodes":[{"id":"","name":"local","status":"online","health":"healthy","is_local":true}]}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"nd_1","name":"web-1","status":"ready","schedulable":true}]`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL})
	if !strings.Contains(stdout, "local (local)") || !strings.Contains(stdout, "web-1") {
		t.Errorf("stdout = %q, want the local node and web-1", stdout)
	}
	jsonOut, _ := runCLIExpectOK(t, []string{"nodes", "list", "--api-url", srv.URL, "--json"})
	if !strings.Contains(jsonOut, `"is_local": true`) && !strings.Contains(jsonOut, `"is_local":true`) {
		t.Errorf("json = %q, want is_local", jsonOut)
	}
}
