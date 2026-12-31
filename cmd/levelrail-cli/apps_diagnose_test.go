package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"testing"
)

func TestRunAppsDiagnose_JSON(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, diagnosisResource{
		Explanation:     "Docker could not pull or find the container image.",
		Suggestion:      "Check the image name and tag.",
		Confidence:      "high",
		MatchedSignals:  []diagnosisSignal{{Source: "deploy_attempt.error", Excerpt: "pull access denied"}},
		DeployAttemptID: "dep_1",
	})
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"apps", "diagnose", "web", "--api-url", srv.URL, "--json"})
	if !strings.Contains(stdout, `"confidence": "high"`) {
		t.Errorf("stdout = %q, want it to contain the confidence field", stdout)
	}
	if gotPath != "/api/v1/apps/web/diagnose" {
		t.Errorf("request path = %q, want /api/v1/apps/web/diagnose", gotPath)
	}
}

func TestRunAppsDiagnose_DeployFlag(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, diagnosisResource{Confidence: "none"})
	t.Cleanup(srv.Close)

	runCLIExpectOK(t, []string{"apps", "diagnose", "web", "--deploy", "dep_old", "--api-url", srv.URL, "--json"})
	if gotPath != "/api/v1/apps/web/diagnose" {
		t.Errorf("request path = %q, want /api/v1/apps/web/diagnose", gotPath)
	}
}

func TestRunAppsDiagnose_Human(t *testing.T) {
	srv := newListEchoServer(t, nil, diagnosisResource{
		Explanation: "The container could not bind to its configured port.",
		Suggestion:  "Free up the port or change app.yaml.",
		Confidence:  "high",
		MatchedSignals: []diagnosisSignal{
			{Source: "deploy_attempt.error", Excerpt: "port is already allocated"},
		},
	})
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"apps", "diagnose", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "could not bind to its configured port") {
		t.Errorf("stdout = %q, want the explanation text", stdout)
	}
	if !strings.Contains(stdout, "port is already allocated") {
		t.Errorf("stdout = %q, want the matched signal excerpt", stdout)
	}
}

func TestRunAppsDiagnose_MissingName(t *testing.T) {
	var stdout, stderr strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "diagnose"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "requires exactly one") {
		t.Errorf("stderr = %q, want a missing-name usage error", stderr.String())
	}
}

func TestPrintConnectCommands(t *testing.T) {
	d := diagnosisResource{}
	if err := json.Unmarshal([]byte(`{"causes":[{"code":"DEPENDENCY_UNREACHABLE","fixes":[{"n":1,"kind":"manual","changes":[{"field":"connection.DATABASE_URL"}]}]}]}`), &d); err != nil {
		t.Fatal(err)
	}
	current := url.URL{Scheme: "postgres", User: url.UserPassword("u", "pw"), Host: "localhost:5432", Path: "/tok3n", RawQuery: "k=v"}
	var out strings.Builder
	printConnectCommands(&out, "lr", "web", d, map[string]string{"DATABASE_URL": current.String()})
	got := out.String()
	for _, want := range []string{"lr apps connect web <database> --env-var DATABASE_URL", "overrides the value now set for DATABASE_URL: postgres://localhost:5432\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "pw") {
		t.Errorf("output %q leaks the password", got)
	}
}

func TestRunAppsDiagnose_Fix(t *testing.T) {
	const applyLater = "apps diagnose shop --fix --yes"
	tests := []struct {
		name, answer, second string
		terminal, noFix      bool
		healthy              bool
		extra                []string
		wantCode, wantPort   int
		want                 []string
	}{
		{name: "no terminal previews", wantCode: exitOK, wantPort: 3000, want: []string{"port: 3000 -> 8080", "preview only", applyLater}},
		{name: "declined", terminal: true, answer: "\n", wantCode: exitOK, wantPort: 3000, want: []string{"Apply and redeploy?", "nothing changed"}},
		{name: "accepted and healthy", terminal: true, answer: "y\n", wantCode: exitOK, wantPort: 8080, want: []string{"fixed: shop is live at https://"}},
		{name: "yes then deploy fails", second: "failed", extra: []string{"--yes"}, wantCode: exitDeployNotHealthy, wantPort: 8080,
			want: []string{"not fixed: deploy d2", "apps diagnose shop --deploy d2 --fix"}},
		{name: "json previews", terminal: true, answer: "y\n", extra: []string{"--json"}, wantCode: exitOK, wantPort: 3000, want: []string{`"applied": false`}},
		{name: "json applies", extra: []string{"--json", "--yes"}, wantCode: exitOK, wantPort: 8080, want: []string{`"fixed": true`}},
		{name: "no fix", noFix: true, wantCode: exitDeployNotHealthy, wantPort: 3000, want: []string{"next: levelrail-cli-test apps logs shop"}},
		{name: "healthy app", healthy: true, wantCode: exitOK, wantPort: 3000, want: []string{"nothing to fix: shop is healthy"}},
		{name: "healthy app json", healthy: true, extra: []string{"--json"}, wantCode: exitOK, wantPort: 3000, want: []string{`"healthy": true`, `"fixed": false`}},
		{name: "refuses apply-fix", extra: []string{"--apply-fix", "1"}, wantCode: exitValidation, wantPort: 3000, want: []string{"cannot be combined"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newFixServer(t, portFix())
			f.diagnosis.DeployAttemptID = "b1"
			f.app = &appResource{Name: "shop", Port: 3000, Image: "shop:abc"}
			if tc.second != "" {
				f.second = tc.second
			}
			if tc.noFix {
				f.diagnosis.Causes = nil
			}
			if tc.healthy {
				f.diagnosis.Causes, f.diagnosis.MatchedSignals, f.diagnosis.Failure, f.diagnosis.Confidence = nil, nil, nil, "none"
			}
			oldAsks, oldIn := deployFixAsks, stdinSource
			t.Cleanup(func() { deployFixAsks, stdinSource = oldAsks, oldIn })
			deployFixAsks = func(_ io.Reader, _, jsonOut bool) bool { return tc.terminal && !jsonOut }
			stdinSource = strings.NewReader(tc.answer)

			args := append([]string{"apps", "diagnose", "shop", "--fix", "--api-url", srv.URL, "--token", "t"}, tc.extra...)
			var out, errb bytes.Buffer
			code := run("levelrail-cli-test", args, &out, &errb, envMap())
			all := out.String() + errb.String()
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d\n%s", code, tc.wantCode, all)
			}
			if f.app.Port != tc.wantPort || f.deployed != (tc.wantPort == 8080) {
				t.Errorf("port = %d, redeployed = %v\n%s", f.app.Port, f.deployed, all)
			}
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("output lacks %q:\n%s", w, all)
				}
			}
			if len(tc.extra) > 0 && tc.extra[0] == "--json" && !json.Valid(out.Bytes()) {
				t.Errorf("stdout is not one JSON document:\n%s", out.String())
			}
		})
	}
}
