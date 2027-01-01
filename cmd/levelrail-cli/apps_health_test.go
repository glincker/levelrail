package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeHealthServer serves GET/PUT/DELETE /api/v1/apps/web/health from an in-memory value.
func fakeHealthServer(t *testing.T, initial *serviceHealth) (*httptest.Server, *[]string, **serviceHealth) {
	t.Helper()
	current := initial
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodPut:
			var h serviceHealth
			_ = json.NewDecoder(r.Body).Decode(&h)
			current = &h
		case http.MethodDelete:
			current = nil
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(appHealthResource{Name: "web", Health: current})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &current
}

func TestRun_AppsHealth_Set(t *testing.T) {
	existingLiveness := &serviceProbe{Path: "/livez"}
	tests := []struct {
		name      string
		args      []string
		check     func(t *testing.T, h *serviceHealth)
		wantInOut string
	}{
		{
			name: "https readiness keeps liveness",
			args: []string{"--probe", "readiness", "--path", "/health", "--scheme", "https", "--tls-skip-verify", "--follow-redirects", "false", "--expected-status", "200-399", "--timeout", "3s"},
			check: func(t *testing.T, h *serviceHealth) {
				r := h.Readiness
				if r == nil || r.Scheme != "https" || !r.TLSSkipVerify || r.FollowRedirects == nil || *r.FollowRedirects || r.ExpectedStatus != "200-399" || r.Timeout != 3e9 {
					t.Errorf("readiness = %+v", r)
				}
				if h.Liveness == nil || h.Liveness.Path != "/livez" {
					t.Errorf("liveness = %+v, want the existing probe kept", h.Liveness)
				}
			},
			wantInOut: "readiness: GET https://:port/health (expect 200-399, redirects not followed, TLS verify off), timeout 3s",
		},
		{
			name: "exec liveness",
			args: []string{"--probe", "liveness", "--exec", "pg_isready -U app", "--failures", "5"},
			check: func(t *testing.T, h *serviceHealth) {
				l := h.Liveness
				if l == nil || strings.Join(l.Exec, "|") != "/bin/sh|-c|pg_isready -U app" || l.Failures != 5 {
					t.Errorf("liveness = %+v", l)
				}
			},
			wantInOut: `liveness: exec "pg_isready -U app", 5 failures`,
		},
		{
			name: "preset fills path interval timeout for readiness",
			args: []string{"--probe", "readiness", "--preset", "healthz"},
			check: func(t *testing.T, h *serviceHealth) {
				r := h.Readiness
				if r == nil || r.Path != "/healthz" || r.Interval != 5e9 || r.Timeout != 2e9 || r.Failures != 0 {
					t.Errorf("readiness = %+v", r)
				}
			},
			wantInOut: "readiness: GET http://:port/healthz (expect 200-299) every 5s, timeout 2s",
		},
		{
			name: "preset fills interval and failures for liveness",
			args: []string{"--probe", "liveness", "--preset", "ping"},
			check: func(t *testing.T, h *serviceHealth) {
				l := h.Liveness
				if l == nil || l.Path != "/ping" || l.Interval != 30e9 || l.Timeout != 0 || l.Failures != 3 {
					t.Errorf("liveness = %+v", l)
				}
			},
			wantInOut: "liveness: GET http://:port/ping (expect 200-299) every 30s, 3 failures",
		},
		{
			name: "explicit path wins over preset",
			args: []string{"--probe", "readiness", "--preset", "healthz", "--path", "/custom"},
			check: func(t *testing.T, h *serviceHealth) {
				if h.Readiness == nil || h.Readiness.Path != "/custom" {
					t.Errorf("readiness = %+v, want path /custom", h.Readiness)
				}
			},
			wantInOut: "readiness: GET http://:port/custom",
		},
		{
			name: "explicit interval and failures win over preset",
			args: []string{"--probe", "liveness", "--preset", "ping", "--interval", "10s", "--failures", "7"},
			check: func(t *testing.T, h *serviceHealth) {
				l := h.Liveness
				if l == nil || l.Path != "/ping" || l.Interval != 10e9 || l.Failures != 7 {
					t.Errorf("liveness = %+v, want interval 10s and 7 failures", l)
				}
			},
			wantInOut: "liveness: GET http://:port/ping (expect 200-299) every 10s, 7 failures",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls, current := fakeHealthServer(t, &serviceHealth{Liveness: existingLiveness})
			args := append([]string{"apps", "health", "set", "web", "--api-url", srv.URL}, tt.args...)
			stdout, _ := runCLIExpectOK(t, args)
			if got := strings.Join(*calls, ","); got != "GET /api/v1/apps/web/health,PUT /api/v1/apps/web/health" {
				t.Errorf("calls = %s", got)
			}
			tt.check(t, *current)
			if !strings.Contains(stdout, tt.wantInOut) {
				t.Errorf("stdout = %q, want containing %q", stdout, tt.wantInOut)
			}
		})
	}
}

func TestRun_AppsHealth_Set_Invalid(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
		want    int
	}{
		{name: "missing probe", args: []string{"--path", "/"}, wantErr: "requires --probe readiness", want: exitUsage},
		{name: "skip verify on http", args: []string{"--probe", "readiness", "--path", "/", "--tls-skip-verify"}, wantErr: "tls_skip_verify only applies to scheme: https"},
		{name: "path and exec", args: []string{"--probe", "readiness", "--path", "/", "--exec", "true"}, wantErr: "not both"},
		{name: "bad follow", args: []string{"--probe", "readiness", "--path", "/", "--follow-redirects", "maybe"}, wantErr: "must be true or false"},
		{name: "unknown preset", args: []string{"--probe", "readiness", "--preset", "nope"}, wantErr: "unknown preset"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append([]string{"apps", "health", "set", "web", "--api-url", "http://unused"}, tt.args...)
			got := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if got == exitOK || (tt.want != 0 && got != tt.want) {
				t.Fatalf("exit = %d, want failure %d", got, tt.want)
			}
			if !strings.Contains(stderr.String()+stdout.String(), tt.wantErr) {
				t.Errorf("output = %q, want containing %q", stderr.String()+stdout.String(), tt.wantErr)
			}
		})
	}
}

func TestRun_AppsHealth_GetAndClear(t *testing.T) {
	srv, calls, current := fakeHealthServer(t, &serviceHealth{Readiness: &serviceProbe{Path: "/ready"}, Liveness: &serviceProbe{Path: "/live"}})

	stdout, _ := runCLIExpectOK(t, []string{"apps", "health", "get", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "readiness: GET http://:port/ready (expect 200-299)") {
		t.Errorf("get stdout = %q", stdout)
	}

	runCLIExpectOK(t, []string{"apps", "health", "clear", "web", "--probe", "liveness", "--api-url", srv.URL})
	if h := *current; h == nil || h.Liveness != nil || h.Readiness == nil {
		t.Errorf("after clearing liveness = %+v", h)
	}

	stdout, _ = runCLIExpectOK(t, []string{"apps", "health", "clear", "web", "--api-url", srv.URL})
	if *current != nil || !strings.Contains(stdout, "no probes configured") {
		t.Errorf("after clear all: health = %+v stdout = %q", *current, stdout)
	}
	if last := (*calls)[len(*calls)-1]; last != "DELETE /api/v1/apps/web/health" {
		t.Errorf("last call = %s", last)
	}
}

func TestRun_AppsHealth_Discover_FoundOnePath(t *testing.T) {
	var gotMethod, gotPath string
	srv := newEchoServer(t, &gotMethod, &gotPath, healthDiscoveryResponse{
		Name: "web",
		Attempts: []healthDiscoveryAttempt{
			{Path: "/healthz", Success: true, LatencyMs: 12},
			{Path: "/health", Success: false, Error: "GET http://127.0.0.1:1/health returned 404, expected 200-299", LatencyMs: 4},
		},
		Found: "/healthz",
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "health", "discover", "web", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web/health/discover" {
		t.Errorf("request = %s %s, want POST /api/v1/apps/web/health/discover", gotMethod, gotPath)
	}
	if !strings.Contains(stdout, "/healthz") || !strings.Contains(stdout, "ok") {
		t.Errorf("stdout = %q, want the successful attempt listed", stdout)
	}
	if !strings.Contains(stdout, "found a working health check at /healthz") {
		t.Errorf("stdout = %q, want the found-path summary", stdout)
	}
}

func TestRun_AppsHealth_Discover_NoMatch(t *testing.T) {
	srv := newListEchoServer(t, nil, healthDiscoveryResponse{
		Name: "web",
		Attempts: []healthDiscoveryAttempt{
			{Path: "/healthz", Success: false, Error: "connection refused", LatencyMs: 2},
			{Path: "/health", Success: false, Error: "returned 404, expected 200-299", LatencyMs: 3},
		},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "health", "discover", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "connection refused") || !strings.Contains(stdout, "failed") {
		t.Errorf("stdout = %q, want both failed attempts shown", stdout)
	}
	if !strings.Contains(stdout, "no single clear match") {
		t.Errorf("stdout = %q, want the no-match summary, never a silent guess", stdout)
	}
}

func TestRun_AppsHealth_Discover_JSON(t *testing.T) {
	srv := newListEchoServer(t, nil, healthDiscoveryResponse{
		Name:     "web",
		Attempts: []healthDiscoveryAttempt{{Path: "/healthz", Success: true, LatencyMs: 9}},
		Found:    "/healthz",
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "health", "discover", "web", "--api-url", srv.URL, "--output", "json"})
	var resp healthDiscoveryResponse
	if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
		t.Fatalf("decode JSON output: %v, stdout = %q", err, stdout)
	}
	if resp.Found != "/healthz" || len(resp.Attempts) != 1 {
		t.Errorf("decoded = %+v", resp)
	}
}

func TestRun_AppsHealth_Discover_NotFound(t *testing.T) {
	srv := newJSONErrorServer(t, http.StatusConflict, `{"error":"app has no running container"}`)
	stderr := runCLIExpectAPIError(t, []string{"apps", "health", "discover", "web", "--api-url", srv.URL})
	if !strings.Contains(stderr, "app has no running container") {
		t.Errorf("stderr = %q, want the server's error message", stderr)
	}
}

func TestProbeFlagsTCPProbe(t *testing.T) {
	p, err := probeFlags{which: "startup", tcp: true, interval: "2s", failures: 30}.toProbe()
	if err != nil {
		t.Fatalf("toProbe() error = %v", err)
	}
	if !p.TCP || p.Failures != 30 || p.Path != "" {
		t.Fatalf("probe = %+v, want a tcp probe with 30 failures", p)
	}
	if got := describeProbe(p); !strings.HasPrefix(got, "tcp connect") {
		t.Fatalf("describeProbe() = %q", got)
	}
	if _, err := (probeFlags{which: "startup", tcp: true, path: "/x"}).toProbe(); err == nil {
		t.Fatal("tcp with a path must be rejected")
	}
}

func TestProbeFlagsPort(t *testing.T) {
	p, err := probeFlags{which: "readiness", path: "/healthz", port: 9090}.toProbe()
	if err != nil {
		t.Fatalf("toProbe() error = %v", err)
	}
	if p.Port != 9090 || !strings.Contains(describeProbe(p), "port 9090") {
		t.Fatalf("probe = %+v, described %q", p, describeProbe(p))
	}
	if _, err := (probeFlags{which: "readiness", exec: "true", port: 9090}).toProbe(); err == nil {
		t.Fatal("a port on an exec probe must be rejected")
	}
}
