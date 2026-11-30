package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"testing"
)

// stubFeedback swaps the opener and stdin; it records every URL the command tried to open.
func stubFeedback(t *testing.T, stdin string, piped bool) *[]string {
	t.Helper()
	oldOpen, oldStdin, oldPiped := feedbackOpen, feedbackStdin, feedbackStdinPiped
	t.Cleanup(func() { feedbackOpen, feedbackStdin, feedbackStdinPiped = oldOpen, oldStdin, oldPiped })
	var opened []string
	feedbackOpen = func(_ context.Context, u string) error { opened = append(opened, u); return nil }
	feedbackStdin = strings.NewReader(stdin)
	feedbackStdinPiped = func(io.Reader) bool { return piped }
	return &opened
}

func runFeedbackForTest(t *testing.T, env map[string]string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	var out, errOut bytes.Buffer
	code = run("levelrail-cli", append([]string{"feedback"}, args...), &out, &errOut, fakeEnv(env))
	return out.String(), errOut.String(), code
}

func feedbackQuery(t *testing.T, link string) url.Values {
	t.Helper()
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		t.Fatalf("parse %q: %v", link, err)
	}
	return u.Query()
}

func TestFeedbackBugURLUsesTheRealTemplate(t *testing.T) {
	stubFeedback(t, "", false)
	out, _, code := runFeedbackForTest(t, map[string]string{"CI": "1"}, "bug", "--title", "deploy hangs")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasPrefix(out, "https://github.com/glincker/levelrail/issues/new?") {
		t.Fatalf("url %q", out)
	}
	q := feedbackQuery(t, out)
	if q.Get("template") != "bug_report.yml" || q.Get("title") != "bug: deploy hangs" || q.Get("labels") != "type/fix,needs-triage" || q.Get("component") != "CLI" {
		t.Fatalf("query %v", q)
	}
	for _, want := range []string{"CLI version: ", "OS and arch: ", "Install method: ", "Server version: "} {
		if !strings.Contains(q.Get("context"), want) {
			t.Errorf("body lacks %q: %s", want, q.Get("context"))
		}
	}
}

func TestFeedbackIdeaAndQuestion(t *testing.T) {
	stubFeedback(t, "", false)
	out, _, _ := runFeedbackForTest(t, map[string]string{"CI": "1"}, "idea")
	if q := feedbackQuery(t, out); q.Get("template") != "feature_request.yml" || !strings.HasPrefix(q.Get("title"), "feat: ") {
		t.Fatalf("idea query %v", q)
	}
	out, _, _ = runFeedbackForTest(t, map[string]string{"CI": "1"}, "question", "--title", "how do I pin a node")
	if !strings.Contains(out, "/discussions/new?") || feedbackQuery(t, out).Get("category") != "q-a" {
		t.Fatalf("question url %q", out)
	}
	if _, _, code := runFeedbackForTest(t, map[string]string{"CI": "1"}, "rant"); code != exitValidation {
		t.Fatalf("unknown kind exit %d", code)
	}
}

func TestFeedbackNeverOpensABrowserWhenNonInteractive(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		args []string
	}{
		"CI":                {map[string]string{"CI": "1"}, []string{"feedback", "bug"}},
		"env":               {map[string]string{"LEVELRAIL_NON_INTERACTIVE": "1"}, []string{"feedback", "bug"}},
		"--non-interactive": {nil, []string{"--non-interactive", "feedback", "bug"}},
		"--print":           {nil, []string{"feedback", "bug", "--print"}},
		"--json":            {nil, []string{"feedback", "bug", "--json"}},
	} {
		t.Run(name, func(t *testing.T) {
			opened := stubFeedback(t, "", false)
			var out, errOut bytes.Buffer
			t.Setenv("HOME", t.TempDir())
			if code := run("levelrail-cli", tc.args, &out, &errOut, fakeEnv(tc.env)); code != exitOK {
				t.Fatalf("exit %d: %s", code, errOut.String())
			}
			if len(*opened) != 0 {
				t.Fatalf("opened a browser: %v", *opened)
			}
			if !strings.Contains(out.String(), "https://github.com/glincker/levelrail/issues/new?") {
				t.Fatalf("no URL on stdout: %q", out.String())
			}
		})
	}
}

func TestFeedbackOpensTheBrowserInteractively(t *testing.T) {
	opened := stubFeedback(t, "", false)
	out, errOut, code := runFeedbackForTest(t, nil, "bug")
	if code != exitOK || len(*opened) != 1 || out != "" {
		t.Fatalf("exit %d opened %v stdout %q", code, *opened, out)
	}
	if !strings.Contains(errOut, "read it before you submit") {
		t.Fatalf("stderr %q", errOut)
	}
}

func TestFeedbackRedactsThePipedError(t *testing.T) {
	// Fake values built at runtime: none is a real credential.
	fakeToken := "lr_" + strings.Repeat("a1B2", 8)
	fakeKey := "AKIA" + strings.Repeat("Z9", 8)
	piped := strings.Join([]string{
		"$ levelrail-cli apps deploy web --token " + fakeToken,
		"error: request POST https://cp.example.internal:8443/api/v1/apps/web/deploys failed",
		"Authorization: Bearer " + fakeToken,
		"why: dial tcp 10.0.4.17:8443: connect: connection refused",
		"APP_API_TOKEN=" + fakeToken + " AWS_SECRET_ACCESS_KEY=" + fakeKey,
		`{"api_key": "` + fakeKey + `", "detail": "unauthorized: token rejected"}`,
		"config read from /home/alice/.config/levelrail-cli/credentials and C:\\Users\\alice\\app.yaml",
		"contact ops@example.com or node-3.prod.example.org about app.yaml",
	}, "\n")
	stubFeedback(t, piped, true)
	out, _, code := runFeedbackForTest(t, map[string]string{"CI": "1", "APP_PROFILE": "acme-prod"}, "bug", "--include-last-error")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	body := feedbackQuery(t, out).Get("context")
	for _, leak := range []string{fakeToken, fakeKey, "cp.example.internal", "10.0.4.17", "alice", "ops@example.com", "node-3.prod.example.org", "/api/v1", "--token"} {
		if strings.Contains(body, leak) {
			t.Errorf("body leaks %q:\n%s", leak, body)
		}
	}
	for _, keep := range []string{"Last error (redacted)", "connection refused", "unauthorized: token rejected", "app.yaml", "<host>", "<path>", "APP_API_TOKEN=<redacted>"} {
		if !strings.Contains(body, keep) {
			t.Errorf("body lacks %q:\n%s", keep, body)
		}
	}
}

func TestFeedbackKnownProfileIsRedacted(t *testing.T) {
	got := redactFeedback("profile acme-prod has no token", map[string]string{"acme-prod": "<profile>"})
	if got != "profile <profile> has no token" {
		t.Fatalf("got %q", got)
	}
}

func TestFeedbackPipedErrorIsCapped(t *testing.T) {
	stubFeedback(t, strings.Repeat("deploy failed again\n", 400), true)
	out, _, _ := runFeedbackForTest(t, map[string]string{"CI": "1", envFeedbackErrorMaxBytes: "100", envFeedbackURLMax: "100000"}, "bug", "--include-last-error")
	body := feedbackQuery(t, out).Get("context")
	if !strings.Contains(body, "(redacted, truncated)") || strings.Count(body, "deploy failed again") > 6 {
		t.Fatalf("not capped:\n%s", body)
	}
}

func TestFeedbackURLStaysUnderTheLimit(t *testing.T) {
	stubFeedback(t, strings.Repeat("a long error line with words ", 200), true)
	out, errOut, _ := runFeedbackForTest(t, map[string]string{"CI": "1"}, "bug", "--include-last-error", "--json")
	var res feedbackResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json %q: %v", out, err)
	}
	if len(res.URL) > defaultFeedbackURLMax || !res.Truncated {
		t.Fatalf("len %d truncated %v", len(res.URL), res.Truncated)
	}
	if !strings.Contains(feedbackQuery(t, res.URL).Get("context"), "(truncated to fit the issue URL)") || !strings.Contains(errOut, "truncated") {
		t.Fatalf("truncation not reported: %s", errOut)
	}
}

func TestFeedbackIncludeLastErrorWithoutAPipeContinues(t *testing.T) {
	stubFeedback(t, "must not be read", false)
	out, errOut, code := runFeedbackForTest(t, map[string]string{"CI": "1"}, "bug", "--include-last-error")
	if code != exitOK || !strings.Contains(errOut, "nothing was piped in") {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if strings.Contains(feedbackQuery(t, out).Get("context"), "must not be read") {
		t.Fatal("read stdin from a terminal")
	}
}

func TestFeedbackInstallMethodFromPath(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	for path, want := range map[string]string{
		`C:\Users\x\scoop\apps\levelrail-cli\current\levelrail-cli.exe`:                           "scoop",
		`C:\Users\x\AppData\Local\Microsoft\WinGet\Packages\Glincker.Levelrail\levelrail-cli.exe`: "winget",
		"/home/x/go/bin/levelrail-cli":     "go install",
		"/opt/homebrew/bin/levelrail-cli":  "brew",
		"/usr/bin/levelrail-cli":           "system package",
		"/home/x/.local/bin/levelrail-cli": "script",
		"/srv/tools/levelrail-cli":         "unknown",
	} {
		if got := installMethodFromPath(path, none); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}

func TestRedactFeedbackSecretShapes(t *testing.T) {
	tests := []struct{ name, in, leak string }{
		{"colon password", "password: hunter2", "hunter2"},
		{"colon pass quoted", `pass: "correct horse"`, "correct horse"},
		{"authorization token scheme", "Authorization: Token abcdefghijkl", "abcdefghijkl"},
		{"authorization basic", "authorization=Basic dXNlcjpwdw==", "dXNlcjpwdw"},
		{"flag token", "levelrail-cli login --token sekretvalue", "sekretvalue"},
		{"flag token equals", "login --api-key=sekretvalue", "sekretvalue"},
		{"short -p", "login -u bob -p sekretvalue", "sekretvalue"},
		{"pw equals", "pw=sekretvalue", "sekretvalue"},
		{"pass equals", "pass=sekretvalue", "sekretvalue"},
		{"no digits", "token=abcdefghijklmnop", "abcdefghijklmnop"},
		{"ampersand and at", "password=ab&cd@ef", "ab&cd@ef"},
		{"quoted with space", `secret="two words here"`, "two words"},
		{"bearer symbols", "Bearer abc$def!ghi@jkl", "abc$def"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := redactFeedback(tc.in, nil)
			if strings.Contains(got, tc.leak) {
				t.Errorf("%q leaked %q: %s", tc.in, tc.leak, got)
			}
		})
	}
	for _, keep := range []string{"unauthorized: token rejected", "bypass=true passed", "connection refused"} {
		if got := redactFeedback(keep, nil); got != keep {
			t.Errorf("%q changed to %q", keep, got)
		}
	}
}
