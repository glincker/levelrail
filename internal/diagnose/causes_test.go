package diagnose

import (
	"strings"
	"testing"
)

func logs(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }

func TestAnalyzeTopCause(t *testing.T) {
	mem := int64(256 * mib)
	tests := []struct {
		name      string
		in        Input
		wantCode  string
		wantField string
		wantTo    string
	}{
		{"oom flag", Input{Facts: Facts{OOMKilled: true, HasExit: true, ExitCode: 137, MemoryBytes: mem}}, CauseOOMKilled, "resources.memory_bytes", itoa64(512 * mib)},
		{"oom small limit uses step", Input{Facts: Facts{OOMKilled: true, MemoryBytes: 64 * mib}}, CauseOOMKilled, "resources.memory_bytes", itoa64(320 * mib)},
		{"oom custom factor", Input{Facts: Facts{OOMKilled: true, MemoryBytes: 1024 * mib, OOMFactor: 1.5}}, CauseOOMKilled, "resources.memory_bytes", itoa64(1536 * mib)},
		{"oom exit 137 only", Input{Facts: Facts{HasExit: true, ExitCode: 137, MemoryBytes: mem}}, CauseOOMKilled, "resources.memory_bytes", itoa64(512 * mib)},
		{"oom from logs", Input{RecentLogLines: logs("Killed\nfatal: out of memory"), Facts: Facts{MemoryBytes: mem}}, CauseOOMKilled, "resources.memory_bytes", itoa64(512 * mib)},
		{"oom no limit is manual", Input{Facts: Facts{OOMKilled: true}}, CauseOOMKilled, "", ""},
		{"env not set", Input{RecentLogLines: logs("Error: DATABASE_URL is not set")}, CauseMissingEnv, "env.DATABASE_URL", ""},
		{"env required var", Input{RecentLogLines: logs("fatal: required environment variable STRIPE_KEY not provided")}, CauseMissingEnv, "env.STRIPE_KEY", ""},
		{"env node undefined", Input{RecentLogLines: logs("Error: SESSION_SECRET is undefined\n    at Object.<anonymous> (/app/server.js:3:9)")}, CauseMissingEnv, "env.SESSION_SECRET", ""},
		{"env python keyerror", Input{RecentLogLines: logs("Traceback (most recent call last):\n  File \"app.py\", line 4, in <module>\n    url = os.environ['REDIS_URL']\nKeyError: 'REDIS_URL'")}, CauseMissingEnv, "env.REDIS_URL", ""},
		{"env pydantic", Input{RecentLogLines: logs("pydantic_core._pydantic_core.ValidationError: 1 validation error for Settings\ndatabase_url\n  Field required [type=missing, input_value={}, input_type=dict]")}, CauseMissingEnv, "env.DATABASE_URL", ""},
		{"env zod", Input{RecentLogLines: logs("Invalid environment variables: { AUTH_SECRET: [ 'Required' ] }")}, CauseMissingEnv, "env.AUTH_SECRET", ""},
		{"env zod path", Input{RecentLogLines: logs("ZodError: [\n  {\n    \"code\": \"invalid_type\",\n    \"path\": [ \"API_TOKEN\" ],\n    \"message\": \"Required\"\n  }\n]")}, CauseMissingEnv, "env.API_TOKEN", ""},
		{"env go envconfig", Input{RecentLogLines: logs("envconfig.Process: required key PG_DSN missing value")}, CauseMissingEnv, "env.PG_DSN", ""},
		{"env skips configured", Input{RecentLogLines: logs("Error: DATABASE_URL is not set\nError: API_KEY is not set"), Facts: Facts{EnvKeys: []string{"DATABASE_URL"}}}, CauseMissingEnv, "env.API_KEY", ""},
		{"port in use docker", Input{Attempt: &AttemptInput{Status: "failed", Error: "Bind for 0.0.0.0:8080 failed: port is already allocated"}}, CausePortInUse, "", ""},
		{"port in use node", Input{RecentLogLines: logs("Error: listen EADDRINUSE: address already in use :::3000")}, CausePortInUse, "", ""},
		{"port in use go", Input{RecentLogLines: logs("listen tcp :8080: bind: address already in use")}, CausePortInUse, "", ""},
		{"permission node", Input{RecentLogLines: logs("Error: EACCES: permission denied, open '/data/db.sqlite'")}, CausePermissionDenied, "", ""},
		{"permission python", Input{RecentLogLines: logs("PermissionError: [Errno 13] Permission denied: '/var/lib/app/cache'")}, CausePermissionDenied, "", ""},
		{"permission mkdir", Input{RecentLogLines: logs("mkdir: cannot create directory '/data/uploads': Permission denied")}, CausePermissionDenied, "", ""},
		{"exec format", Input{RecentLogLines: logs("standard_init_linux.go:228: exec user process caused: exec format error")}, CauseExecFormatError, "", ""},
		{"platform mismatch", Input{Attempt: &AttemptInput{Status: "failed", Error: "image with reference x was found but its platform (linux/amd64) does not match the specified platform (linux/arm64); no matching manifest for linux/arm64/v8"}}, CauseExecFormatError, "", ""},
		{"cmd not found exec", Input{RecentLogLines: logs(`OCI runtime create failed: runc create failed: unable to start container process: exec: "gunicorn": executable file not found in $PATH: unknown`)}, CauseCommandNotFound, "", ""},
		{"cmd not found sh", Input{RecentLogLines: logs("/bin/sh: 1: next: not found")}, CauseCommandNotFound, "", ""},
		{"cmd exit 127", Input{Facts: Facts{HasExit: true, ExitCode: 127}}, CauseCommandNotFound, "", ""},
		{"entrypoint crlf", Input{RecentLogLines: logs("exec /usr/local/bin/docker-entrypoint.sh: no such file or directory")}, CauseCommandNotFound, "", ""},
		{"healthcheck 404", Input{Facts: Facts{HealthPath: "/health"}, Conditions: []ConditionInput{{Type: "Ready", Status: "False", Reason: "ProbeFailed", Message: "readiness probe GET /health returned status 404"}}}, CauseHealthcheckFail, "health.readiness.path", "/healthz"},
		{"healthcheck 404 skips current", Input{Facts: Facts{HealthPath: "/healthz"}, Conditions: []ConditionInput{{Type: "Ready", Status: "False", Reason: "ProbeFailed", Message: "readiness probe returned 404 Not Found"}}}, CauseHealthcheckFail, "health.readiness.path", "/health"},
		{"healthcheck refused", Input{Facts: Facts{Port: 3000}, Conditions: []ConditionInput{{Type: "Ready", Status: "False", Reason: "ProbeFailed", Message: "readiness probe: dial tcp 127.0.0.1:3000: connection refused"}}}, CauseHealthcheckFail, "", ""},
		{"healthcheck timeout", Input{Attempt: &AttemptInput{Status: "failed", Error: "timed out waiting for readiness"}}, CauseHealthcheckFail, "", ""},
		{"wrong port sockets", Input{Facts: Facts{Port: 3000, ListeningPorts: []int{8080}}}, CauseWrongPort, "port", "8080"},
		{"wrong port logs", Input{Facts: Facts{Port: 3000}, RecentLogLines: logs("Server listening on port 8000"), Conditions: []ConditionInput{{Type: "Ready", Message: "readiness probe timed out"}}}, CauseWrongPort, "port", "8000"},
		{"wrong port uvicorn", Input{Facts: Facts{Port: 3000}, RecentLogLines: logs("INFO:     Uvicorn running on http://0.0.0.0:8000 (Press CTRL+C to quit)"), Attempt: &AttemptInput{Error: "timed out waiting for readiness"}}, CauseWrongPort, "port", "8000"},
		{"wrong port vite", Input{Facts: Facts{Port: 3000}, RecentLogLines: logs("  Local:   http://localhost:5173/"), Attempt: &AttemptInput{Error: "readiness probe failed"}}, CauseWrongPort, "port", "5173"},
		{"wrong port expose", Input{Facts: Facts{Port: 3000, ExposedPorts: []int{80}}, Attempt: &AttemptInput{Error: "timed out waiting for readiness"}}, CauseWrongPort, "port", "80"},
		{"pull not found", Input{Attempt: &AttemptInput{Status: "failed", Error: "manifest for acme/web:v9 not found: manifest unknown: manifest unknown"}}, CauseImagePullFailed, "", ""},
		{"pull auth", Input{Attempt: &AttemptInput{Status: "failed", Error: "Head https://registry/v2/x/manifests/latest: unauthorized: authentication required"}}, CauseImagePullFailed, "", ""},
		{"pull rate limit", Input{Attempt: &AttemptInput{Status: "failed", Error: "toomanyrequests: You have reached your pull rate limit"}}, CauseImagePullFailed, "", ""},
		{"build out of disk", Input{Facts: Facts{BuildFailed: true}, RecentLogLines: logs("#12 ERROR: failed to copy: write /var/lib/x: no space left on device")}, CauseBuildOutOfDisk, "", ""},
		{"dockerfile path fix", Input{Facts: Facts{BuildFailed: true, BuildType: "dockerfile", BuildPath: "Dockerfile", DockerfileCandidates: []string{"Dockerfile", "docker/web.Dockerfile"}}, RecentLogLines: logs("ERROR: failed to solve: failed to read dockerfile: open Dockerfile: no such file or directory")}, CauseWrongDockerfilePath, GitSourceBuildPathField, "docker/web.Dockerfile"},
		{"dockerfile path no candidate is manual", Input{Facts: Facts{BuildFailed: true, BuildType: "dockerfile", BuildPath: "Dockerfile"}, RecentLogLines: logs("failed to read dockerfile: open Dockerfile: no such file or directory")}, CauseWrongDockerfilePath, "", ""},
		{"enospc", Input{RecentLogLines: logs("npm ERR! code ENOSPC")}, CauseBuildOutOfDisk, "", ""},
		{"crashloop generic", Input{Crashloop: &CrashloopInput{Firing: true, RestartCount: 6, RestartCountThreshold: 3, RestartWindow: "10m"}}, CauseCrashloopGeneric, "", ""},
		{"exit code generic", Input{Facts: Facts{HasExit: true, ExitCode: 1}, RecentLogLines: logs("something odd happened")}, CauseCrashloopGeneric, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(tc.in)
			if len(causes) == 0 {
				t.Fatalf("no causes, want %s", tc.wantCode)
			}
			var got *Cause
			for i := range causes {
				if causes[i].Code == tc.wantCode {
					got = &causes[i]
					break
				}
			}
			if got == nil {
				t.Fatalf("causes %v lack %s", codes(causes), tc.wantCode)
			}
			if len(got.Evidence) == 0 || len(got.Fixes) == 0 || got.Explanation == "" {
				t.Fatalf("incomplete cause: %+v", got)
			}
			if tc.wantField == "" {
				return
			}
			for _, f := range got.Fixes {
				for _, ch := range f.Changes {
					if ch.Field == tc.wantField && (tc.wantTo == "" || ch.To == tc.wantTo) {
						return
					}
				}
			}
			t.Fatalf("no fix changing %s to %q in %+v", tc.wantField, tc.wantTo, got.Fixes)
		})
	}
}

func codes(cs []Cause) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Code)
	}
	return out
}

func TestAnalyzeNoFalsePositives(t *testing.T) {
	tests := []struct {
		name string
		in   Input
	}{
		{"healthy logs", Input{RecentLogLines: logs("Server listening on port 3000\nGET /healthz 200")}},
		{"port matches", Input{Facts: Facts{Port: 3000, ListeningPorts: []int{3000}}}},
		{"empty", Input{}},
		{"exit zero", Input{Facts: Facts{HasExit: true, ExitCode: 0}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Analyze(tc.in); len(got) != 0 {
				t.Fatalf("unexpected causes %v", codes(got))
			}
		})
	}
}

func TestAnalyzeNumbersFixesAndRanks(t *testing.T) {
	in := Input{
		Facts:          Facts{OOMKilled: true, MemoryBytes: 128 * mib},
		RecentLogLines: logs("Error: DATABASE_URL is not set"),
	}
	causes := Analyze(in)
	if len(causes) != 2 || causes[0].Confidence != ConfidenceHigh {
		t.Fatalf("causes = %v", codes(causes))
	}
	seen := map[int]bool{}
	for _, c := range causes {
		for _, f := range c.Fixes {
			if f.N < 1 || seen[f.N] {
				t.Fatalf("bad fix number %d", f.N)
			}
			seen[f.N] = true
		}
	}
}

func TestMissingEnvRedactsEvidence(t *testing.T) {
	in := Input{RecentLogLines: logs("Error: TOKEN is not set (was Bearer abcdefghijklmnopqrstuvwxyz0123456789)")}
	for _, c := range Analyze(in) {
		for _, e := range c.Evidence {
			if strings.Contains(e.Excerpt, "abcdefghijklmnopqrstuvwxyz0123456789") {
				t.Fatalf("evidence leaked secret: %s", e.Excerpt)
			}
		}
	}
}

func TestDiagnosePromotesTypedCauseWhenLegacyUnmatched(t *testing.T) {
	res := Diagnose(Input{RecentLogLines: logs("Error: DATABASE_URL is not set")})
	if res.Confidence != ConfidenceHigh || len(res.Causes) == 0 || res.Causes[0].Code != CauseMissingEnv {
		t.Fatalf("res = %+v", res)
	}
}

const minecraftEULALog = `[init] [ERROR] Please accept the Minecraft EULA at
[init] [ERROR]   https://account.mojang.com/documents/minecraft_eula
[init] [ERROR] by adding the following immediately after 'docker run':
[init] [ERROR]   -e EULA=TRUE`

func TestAnalyzeImageEnvHint(t *testing.T) {
	repeated := minecraftEULALog + "\n" + minecraftEULALog + "\n" + minecraftEULALog
	causes := Analyze(Input{RecentLogLines: logs(repeated)})
	if len(causes) != 1 || causes[0].Code != CauseMissingEnv {
		t.Fatalf("want one MISSING_ENV cause, got %+v", causes)
	}
	fx := causes[0].Fixes
	if len(fx) != 1 || fx[0].Kind != FixPatch || !fx[0].Redeploy || len(fx[0].Changes) != 1 {
		t.Fatalf("unexpected fixes %+v", fx)
	}
	if c := fx[0].Changes[0]; c.Field != "env.EULA" || c.To != "TRUE" || c.NeedsInput {
		t.Fatalf("unexpected change %+v", c)
	}
	if !strings.Contains(fx[0].Hint, "https://account.mojang.com/documents/minecraft_eula") || fx[0].Label != "Accept the terms and set EULA=TRUE" {
		t.Fatalf("unexpected hint or label %q / %q", fx[0].Hint, fx[0].Label)
	}

	if got := Analyze(Input{RecentLogLines: logs(minecraftEULALog), Facts: Facts{EnvKeys: []string{"EULA"}}}); len(got) != 0 && got[0].Code == CauseMissingEnv {
		t.Fatalf("configured EULA must not produce a cause: %+v", got)
	}

	hostile := strings.Replace(minecraftEULALog, "EULA=TRUE", "EULA=TRUE; rm -rf /", 1)
	got := Analyze(Input{RecentLogLines: logs(hostile)})
	if len(got) != 1 || got[0].Fixes[0].Kind != FixInput || got[0].Fixes[0].Changes[0].To != "" || !got[0].Fixes[0].Changes[0].NeedsInput {
		t.Fatalf("hostile value must fall back to input: %+v", got)
	}
}

func TestAnalyzeFirstDeployFailures(t *testing.T) {
	build := Facts{BuildFailed: true}
	tests := []struct {
		name      string
		in        Input
		wantCode  string
		wantField string
		wantTo    string
		wantKind  string
	}{
		{"start script missing", Input{RecentLogLines: logs("npm ERR! Missing script: \"start\"\nnpm ERR! To see a list of scripts, run: npm run")}, CauseMissingStartCommand, CommandField, "", FixInput},
		{"no start command", Input{RecentLogLines: logs("Error: No start command was found for this project")}, CauseMissingStartCommand, CommandField, "", FixInput},
		{"engines yarn", Input{Facts: build, RecentLogLines: logs("error next@15.1.0: The engine \"node\" is incompatible with this module. Expected version \">=20.9.0\". Got \"18.17.1\"")}, CauseNodeVersion, "", "", FixManual},
		{"engines next", Input{Facts: build, RecentLogLines: logs("You are using Node.js 18.17.1. For Next.js, Node.js version >=20.9.0 is required.")}, CauseNodeVersion, "", "", FixManual},
		{"engines npm notsup", Input{Facts: build, RecentLogLines: logs("npm ERR! notsup Required: {\"node\":\">=18 <21\"}")}, CauseNodeVersion, "", "", FixManual},
		{"engines caret", Input{Facts: build, RecentLogLines: logs("The engine \"node\" is incompatible with this module. Expected version \"^22.0.0\". Got \"20.1.0\"")}, CauseNodeVersion, "", "", FixManual},
		{"next public missing", Input{Facts: build, RecentLogLines: logs("Error: NEXT_PUBLIC_API_URL is not defined\n    at build (next.config.js:4)")}, CauseBuildPublicEnv, "env.NEXT_PUBLIC_API_URL", "", FixInput},
		{"vite public zod", Input{Facts: build, RecentLogLines: logs("Invalid environment variables: { VITE_API_BASE: [ 'Required' ] }")}, CauseBuildPublicEnv, "env.VITE_API_BASE", "", FixInput},
		{"build oom heap", Input{Facts: build, RecentLogLines: logs("FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory")}, CauseBuildOOM, "", "", FixManual},
		{"build oom killed", Input{Facts: build, RecentLogLines: logs("process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 137")}, CauseBuildOOM, "", "", FixManual},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(tc.in)
			var got *Cause
			for i := range causes {
				if causes[i].Code == tc.wantCode {
					got = &causes[i]
				}
			}
			if got == nil {
				t.Fatalf("causes %v lack %s", codes(causes), tc.wantCode)
			}
			if len(got.Evidence) == 0 || len(got.Fixes) == 0 || got.Fixes[0].Kind != tc.wantKind {
				t.Fatalf("incomplete cause: %+v", got)
			}
			if tc.wantField != "" {
				ch := got.Fixes[0].Changes[0]
				if ch.Field != tc.wantField || (tc.wantTo != "" && ch.To != tc.wantTo) {
					t.Fatalf("change %+v", ch)
				}
			}
		})
	}
}

func TestBuildPublicEnvNotAlsoMissingEnv(t *testing.T) {
	causes := Analyze(Input{Facts: Facts{BuildFailed: true}, RecentLogLines: logs("Error: NEXT_PUBLIC_API_URL is not defined")})
	for _, c := range causes {
		if c.Code == CauseMissingEnv || c.Code == CauseOOMKilled {
			t.Fatalf("unexpected %s in %v", c.Code, codes(causes))
		}
	}
}

func TestFirstDeployEvidenceMasksSecrets(t *testing.T) {
	causes := Analyze(Input{RecentLogLines: logs("npm ERR! Missing script: \"start\" token=ghp_abcdefghijklmnopqrstuvwxyz0123456789")})
	for _, c := range causes {
		for _, e := range c.Evidence {
			if strings.Contains(e.Excerpt, "ghp_abcdefghijklmnopqrstuvwxyz") {
				t.Fatalf("secret leaked: %s", e.Excerpt)
			}
		}
	}
}

func TestImagePullAuthFailureIsNotReportedAsNotFound(t *testing.T) {
	for _, msg := range []string{
		"failed to resolve reference \"reg.example.com/web:v1\": pull access denied, repository does not exist or may require authorization: authorization failed: no basic auth credentials",
		"Head https://reg.example.com/v2/web/manifests/v1: no basic auth credentials",
	} {
		res := Diagnose(Input{Attempt: &AttemptInput{Status: "failed", Error: msg}})
		if len(res.Causes) == 0 || res.Causes[0].Title != "Registry denied access" {
			t.Fatalf("causes for %q = %+v", msg, res.Causes)
		}
		for _, e := range res.Causes[0].Evidence {
			if !strings.Contains(e.Excerpt, "no basic auth credentials") {
				t.Fatalf("garbled excerpt %q", e.Excerpt)
			}
		}
	}
}
