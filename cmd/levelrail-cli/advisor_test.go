package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/resourceadvisor"
)

type advisorFake struct {
	requests []string
	bodies   []string
}

func (f *advisorFake) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(strings.Builder)
		if r.Body != nil {
			b := make([]byte, 512)
			n, _ := r.Body.Read(b)
			buf.Write(b[:n])
		}
		f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
		f.bodies = append(f.bodies, buf.String())
		w.Header().Set("Content-Type", "application/json")
		action := &resourceadvisor.Action{Type: resourceadvisor.ActionSetMemoryLimit, Value: 256 * 1024 * 1024}
		switch {
		case r.URL.Path == "/api/v1/resource-advisor/findings":
			_ = json.NewEncoder(w).Encode(apiclient.AdvisorFindings{Findings: []apiclient.AdvisorFinding{{
				Finding:   resourceadvisor.Finding{ID: "memory_limit_missing:app:web", Kind: resourceadvisor.KindMemoryLimitMissing, Severity: resourceadvisor.SeveritySuggest, Title: "Set a memory limit on web", Why: "because", Action: action},
				Appliable: true,
			}}})
		case r.URL.Path == "/api/v1/resource-advisor/summary":
			_, _ = w.Write([]byte(`{"total":2,"by_severity":{"suggest":2},"actionable":1,"saving_memory_bytes":0,"top_savings":[]}`))
		case strings.HasSuffix(r.URL.Path, "/apply"):
			confirm := strings.Contains(buf.String(), `"confirm":true`)
			_ = json.NewEncoder(w).Encode(apiclient.AdvisorApplyResult{FindingID: "memory_limit_missing:app:web", Resource: resourceadvisor.Ref{Kind: "app", Name: "web"}, Action: action,
				After: apiclient.AdvisorSettings{MemoryBytes: action.Value}, ConfirmRequired: !confirm, Applied: confirm})
		case strings.HasSuffix(r.URL.Path, "/snooze"):
			_, _ = w.Write([]byte(`{"id":"x","state":"snoozed","snoozed_until":"2026-10-18T00:00:00Z"}`))
		case strings.HasSuffix(r.URL.Path, "/dismiss"):
			_, _ = w.Write([]byte(`{"id":"x","state":"dismissed"}`))
		case r.URL.Path == "/api/v1/settings/beta-features/resource-advisor":
			_, _ = w.Write([]byte(`{"feature":"resource-advisor","enabled":true,"source":"settings"}`))
		default:
			http.NotFound(w, r)
		}
	})
}

func TestRun_Advisor(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantOut    string
		wantReq    string
		wantInBody string
	}{
		{"findings with filters", []string{"advisor", "findings", "--resource", "app:web", "--severity", "suggest", "--all"}, "no limit -> 256 MiB", "GET /api/v1/resource-advisor/findings?include=hidden&resource=app%3Aweb&severity=suggest", ""},
		{"summary", []string{"advisor", "summary"}, "findings: 2", "GET /api/v1/resource-advisor/summary", ""},
		{"apply previews by default", []string{"advisor", "apply", "memory_limit_missing:app:web"}, "preview only, nothing changed", "POST /api/v1/resource-advisor/findings/memory_limit_missing:app:web/apply", `"confirm":false`},
		{"apply with yes confirms", []string{"advisor", "apply", "memory_limit_missing:app:web", "--yes"}, "applied", "POST /api/v1/resource-advisor/findings/memory_limit_missing:app:web/apply", `"confirm":true`},
		{"snooze sends the duration", []string{"advisor", "snooze", "x", "--for", "2d"}, "snoozed x until", "POST /api/v1/resource-advisor/findings/x/snooze", `"duration":"2d"`},
		{"dismiss", []string{"advisor", "dismiss", "x"}, "dismissed x", "POST /api/v1/resource-advisor/findings/x/dismiss", ""},
		{"enable switches the beta", []string{"advisor", "enable"}, "is on", "PUT /api/v1/settings/beta-features/resource-advisor", `"enabled":true`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &advisorFake{}
			srv := httptest.NewServer(f.handler())
			defer srv.Close()
			out, _ := runCLIExpectOK(t, append(tc.args, "--api-url", srv.URL))
			if !strings.Contains(out, tc.wantOut) {
				t.Fatalf("output %q missing %q", out, tc.wantOut)
			}
			// --yes previews first, then confirms with the previewed value.
			calls := 1
			if slices.Contains(tc.args, "--yes") {
				calls = 2
			}
			if len(f.requests) != calls || f.requests[calls-1] != tc.wantReq {
				t.Fatalf("requests = %v, want %s", f.requests, tc.wantReq)
			}
			if tc.wantInBody != "" && !strings.Contains(f.bodies[calls-1], tc.wantInBody) {
				t.Fatalf("body %q missing %q", f.bodies[calls-1], tc.wantInBody)
			}
			if calls == 2 && !strings.Contains(f.bodies[1], `"value":268435456`) {
				t.Fatalf("confirm body %q does not pin the previewed value", f.bodies[1])
			}
		})
	}
}

func TestRun_AdvisorUsage(t *testing.T) {
	var stdout, stderr strings.Builder
	if code := runAdvisor("cli", nil, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitUsage || !strings.Contains(stderr.String(), "beta") {
		t.Fatalf("no args = %d, %q", code, stderr.String())
	}
	stderr.Reset()
	if code := runAdvisor("cli", []string{"bogus"}, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitUsage {
		t.Fatalf("unknown verb = %d", code)
	}
}

func TestRun_AdvisorApplyIdleDatabases(t *testing.T) {
	var slept []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/resource-advisor/findings" {
			var list apiclient.AdvisorFindings
			for _, name := range []string{"busy", "spare"} {
				list.Findings = append(list.Findings, apiclient.AdvisorFinding{Finding: resourceadvisor.Finding{
					ID: "idle_database:database:" + name, Kind: resourceadvisor.KindIdleDatabase,
					Resource: resourceadvisor.Ref{Kind: resourceadvisor.ResourceDatabase, Name: name},
				}})
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		if r.Method == http.MethodPost {
			slept = append(slept, r.URL.Path)
		}
		if strings.Contains(r.URL.Path, "/busy/") {
			_, _ = w.Write([]byte(`{"name":"busy","eligible":false,"blockers":[{"code":"linked","detail":"an app uses it"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"spare","eligible":true,"blockers":[]}`))
	}))
	defer srv.Close()
	args := []string{"advisor", "apply", "--kind", "idle-database", "--all", "--api-url", srv.URL}
	out, _ := runCLIExpectOK(t, args)
	if len(slept) != 0 || !strings.Contains(out, "database:spare: would put to sleep") || !strings.Contains(out, "an app uses it") {
		t.Fatalf("preview slept %v, output %q", slept, out)
	}
	out, _ = runCLIExpectOK(t, append(args, "--yes"))
	if !slices.Equal(slept, []string{"/api/v1/databases/spare/sleep/now"}) || !strings.Contains(out, "database:spare: put to sleep") {
		t.Fatalf("slept %v, output %q", slept, out)
	}
}
