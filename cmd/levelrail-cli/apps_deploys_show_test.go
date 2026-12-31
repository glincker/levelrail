package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsDeploysShow(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/phases") {
			gotPath = r.URL.Path
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(deployAttemptResource{
			ID: "dep_2", ServiceName: "web", Status: "failed", Image: "web:2", StartedAt: time.Now(),
			Failure: &apiclient.DeployFailure{Code: "missing_env", Cause: "A required variable has no value.", SuggestedFix: "Set API_KEY.", DocsURL: "/deploy-failures#missing_env", LogExcerpt: "line one\nline two", DeployID: "dep_2", App: "web"},
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "deploys", "show", "web", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web/deploys/latest" {
		t.Fatalf("path = %q", gotPath)
	}
	for _, want := range []string{"missing_env", "Set API_KEY.", "/deploy-failures#missing_env", "line two"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q: %s", want, stdout)
		}
	}

	jsonOut, _ := runCLIExpectOK(t, []string{"apps", "deploys", "show", "web", "dep_2", "--json", "--api-url", srv.URL})
	var got deployAttemptResource
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil || got.Failure == nil || got.Failure.Code != "missing_env" {
		t.Fatalf("json output = %q (%v)", jsonOut, err)
	}
	if gotPath != "/api/v1/apps/web/deploys/dep_2" {
		t.Fatalf("path = %q", gotPath)
	}
}

func TestPrintDeployCompareExtras(t *testing.T) {
	cmp := deployCompareResource{
		From:        deployCompareSide{ImageDigest: "sha256:1"},
		To:          deployCompareSide{ImageDigest: "sha256:2"},
		EnvChanges:  []apiclient.DeployCompareEnvChange{{Key: "API_URL", Status: "added"}},
		Commits:     []apiclient.GitCommitSummary{{SHA: "abcdef123456", Message: "fix: x\n\nbody"}},
		CommitsNote: "ignored when commits exist",
	}
	var buf bytes.Buffer
	printDeployCompareExtras(&buf, cmp)
	for _, want := range []string{"digest: sha256:1 -> sha256:2", "added    API_URL", "abcdef1 fix: x"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("output missing %q:\n%s", want, buf.String())
		}
	}
}

func TestRun_AppsDeploysShowPhases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/phases") {
			_, _ = w.Write([]byte(`{"deploy_id":"dep_3","phases":[{"phase":"build","status":"running","duration_ms":61000}],"eta_ms":180000}`))
			return
		}
		_ = json.NewEncoder(w).Encode(deployAttemptResource{ID: "dep_3", ServiceName: "web", Status: "running", Image: "web:3", StartedAt: time.Now()})
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"apps", "deploys", "show", "web", "--api-url", srv.URL})
	for _, want := range []string{"phases:", "build", "running", "1m1s", "3m0s left"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q: %s", want, stdout)
		}
	}
}

func TestDeployETALine(t *testing.T) {
	secs := func(v int64) *int64 { return &v }
	cases := []struct {
		name string
		ph   apiclient.DeployPhases
		want string
	}{
		{"app", apiclient.DeployPhases{ETASeconds: secs(100), ETABasis: "app_history", Samples: 5}, "about 1m40s left, based on your last 5 deploys"},
		{"whole minute", apiclient.DeployPhases{ETASeconds: secs(60), ETABasis: "app_history", Samples: 3}, "about 1m left, based on your last 3 deploys"},
		{"platform", apiclient.DeployPhases{ETASeconds: secs(45), ETABasis: "platform_history", Samples: 4}, "about 45s left, based on the last 4 deploys on this server"},
		{"none", apiclient.DeployPhases{ETABasis: "none"}, ""},
		{"legacy", apiclient.DeployPhases{ETAMS: secs(180000)}, "about 3m0s left"},
	}
	for _, c := range cases {
		if got := deployETALine(c.ph); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPrintDeployResume(t *testing.T) {
	const interrupted = "interrupted: the control plane restarted while this deploy was running"
	for _, tc := range []struct {
		name string
		in   deployAttemptResource
		want []string
	}{
		{"no restart", deployAttemptResource{Reason: "RollbackTo: v1"}, nil},
		{"resumed", deployAttemptResource{Reason: "recovered: the control plane restarted after this deploy cut over"}, []string{"rollout continued"}},
		{"image deploy", deployAttemptResource{ServiceName: "web", Image: "web:2", Reason: interrupted}, []string{"lr apps deploy web --image web:2"}},
		{"git deploy", deployAttemptResource{ServiceName: "web", Image: "web:2", CommitSHA: "abc", Reason: interrupted}, []string{"lr apps deploy web --commit abc", "may already be applied"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			printDeployResume(&out, "lr", tc.in)
			if tc.want == nil && out.Len() != 0 {
				t.Errorf("output = %q, want none", out.String())
			}
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output = %q, want %q", out.String(), w)
				}
			}
		})
	}
}

func TestPrintDiagnosisDropsUnknownFailureBesideACause(t *testing.T) {
	d := diagnosisResource{Failure: &apiclient.DeployFailure{Code: "unknown", Cause: "no class matched"}}
	var alone bytes.Buffer
	printDiagnosisHuman(&alone, d)
	if !strings.Contains(alone.String(), "failure:  unknown") {
		t.Fatalf("lone unknown failure hidden:\n%s", alone.String())
	}
	d.Causes = append(d.Causes, apiclient.DiagnosisCause{Code: "IMAGE_PULL_FAILED"})
	var both bytes.Buffer
	printDiagnosisHuman(&both, d)
	if strings.Contains(both.String(), "failure:") {
		t.Fatalf("unknown failure printed beside a cause:\n%s", both.String())
	}
}
