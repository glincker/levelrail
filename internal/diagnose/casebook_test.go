package diagnose

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/lognorm"
)

// casebook labels real failure shapes with every cause Analyze should report,
// so an extra cause counts against precision, not only a missed one against recall.
func casebook() []struct {
	name string
	in   Input
	want []string
} {
	failedAttempt := &AttemptInput{Status: "failed", Error: "deploy did not finish"}
	build := Facts{BuildFailed: true}
	return []struct {
		name string
		in   Input
		want []string
	}{
		{"oom killed", Input{Facts: Facts{OOMKilled: true, HasExit: true, ExitCode: 137, MemoryBytes: 256 * mib}}, []string{CauseOOMKilled}},
		{"forced stop is not oom", Input{Facts: Facts{HasExit: true, ExitCode: 137, ForcedStop: true}}, []string{CauseForcedStop}},
		{"node heap full", Input{RecentLogLines: logs("FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory")}, []string{CauseNodeHeapLimit}},
		{"file watch limit", Input{RecentLogLines: logs("Error: ENOSPC: System limit for number of file watchers reached, watch '/app/src'")}, []string{CauseFileWatchLimit}},
		{"wrong architecture", Input{RecentLogLines: logs("exec user process caused: exec format error")}, []string{CauseExecFormatError}},
		{"port taken", Input{RecentLogLines: logs("Error: listen EADDRINUSE: address already in use :::3000")}, []string{CausePortInUse}},
		{"volume not writable", Input{RecentLogLines: logs("Error: EACCES: permission denied, open '/data/db.sqlite'")}, []string{CausePermissionDenied}},
		{"missing binary", Input{RecentLogLines: logs(`exec: "gunicorn": executable file not found in $PATH`)}, []string{CauseCommandNotFound}},
		{"missing image tag", Input{Attempt: &AttemptInput{Status: "failed", Error: "manifest for nginx:nope not found: manifest unknown"}}, []string{CauseImagePullFailed}},
		{"refused network", Input{Conditions: []ConditionInput{{Type: "Ready", Status: "False", Reason: "EnsureNetworkFailed",
			Message: "networks.lan: network refused: ipv4_address 172.28.5.10 is already used, pick another address"}}}, []string{CauseNetworkRefused}},
		{"stale lockfile", Input{RecentLogLines: logs("ERR_PNPM_OUTDATED_LOCKFILE Cannot install with frozen-lockfile"), Facts: build}, []string{CauseLockfileOutdated}},
		{"dependency conflict", Input{RecentLogLines: logs("npm error code ERESOLVE\nnpm error ERESOLVE unable to resolve dependency tree"), Facts: build}, []string{CauseDependencyConflict}},
		{"windows line endings", Input{RecentLogLines: logs("/bin/sh^M: bad interpreter: No such file or directory")}, []string{CauseScriptLineEndings}},
		{"tables never created", Input{RecentLogLines: logs(`ERROR: relation "users" does not exist`)}, []string{CauseSchemaMissing}},
		{"env not set", Input{RecentLogLines: logs("Error: DATABASE_URL is not set")}, []string{CauseMissingEnv}},
		{"wrong dockerfile path", Input{RecentLogLines: logs("failed to read dockerfile: open Dockerfile: no such file or directory"), Facts: Facts{BuildFailed: true, BuildType: "dockerfile", BuildPath: "Dockerfile"}}, []string{CauseWrongDockerfilePath}},
		{"build step failed", Input{RecentLogLines: logs(`process "/bin/sh -c npm run build" did not complete successfully: exit code: 1`), Facts: build}, []string{CauseBuildStepFailed}},
		{"build disk full", Input{RecentLogLines: logs("write /var/lib/docker/tmp: no space left on device"), Facts: build}, []string{CauseBuildOutOfDisk}},
		{"kernel fault", Input{Facts: Facts{HasExit: true, KernelFault: "I/O error on the data disk"}}, []string{CauseKernelFault}},
		{"provider outage", Input{Attempt: failedAttempt, Facts: Facts{ProviderOutage: "The registry provider reports degraded service"}}, []string{CauseProviderOutage}},
		{"database host unknown", Input{RecentLogLines: logs("Error: getaddrinfo ENOTFOUND db")}, []string{CauseDependencyUnreachable}},
		{"module missing at start", Input{RecentLogLines: logs("Error: Cannot find module 'express'"), Facts: Facts{HasExit: true, ExitCode: 1}}, []string{CauseCrashloopGeneric}},

		{"private registry refused in a build log", Input{RecentLogLines: logs("failed to resolve source metadata: registry.example.com/base:1: unauthorized"), Facts: build}, []string{CauseImagePullFailed}},
		{"package login is not an image pull", Input{RecentLogLines: logs("npm ERR! 401 Unauthorized - GET https://registry.npmjs.org/@acme%2fui"), Facts: build}, []string{CausePackageLoginRefused}},

		{"rejected request is not a registry", Input{RecentLogLines: logs("POST /api/login 401 Unauthorized")}, nil},
		{"app rate limit is not a registry", Input{RecentLogLines: logs("warn: rate limit exceeded for client 10.0.0.1")}, nil},
		{"kernel fault while running", Input{Facts: Facts{KernelFault: "I/O error on the data disk"}}, nil},
		{"no signals", Input{}, nil},
		{"normal startup", Input{RecentLogLines: logs("server listening on 0.0.0.0:3000"), Facts: Facts{Port: 3000}}, nil},
		{"request log", Input{RecentLogLines: logs("GET /health 200 3ms")}, nil},
		{"application miss", Input{RecentLogLines: logs("warn: user 42 not found")}, nil},
		{"configured variable", Input{RecentLogLines: logs("Error: DATABASE_URL is not set"), Facts: Facts{EnvKeys: []string{"DATABASE_URL"}}}, nil},
		{"outage without a failed deploy", Input{Facts: Facts{ProviderOutage: "The registry provider reports degraded service"}}, nil},
	}
}

func TestCasebookPrecisionAndRecall(t *testing.T) {
	var found, extra, missed int
	for _, c := range casebook() {
		got := codes(Analyze(c.in))
		for _, code := range got {
			if slices.Contains(c.want, code) {
				found++
				continue
			}
			extra++
			t.Errorf("%s: unexpected cause %s", c.name, code)
		}
		for _, code := range c.want {
			if !slices.Contains(got, code) {
				missed++
				t.Errorf("%s: missed cause %s, got %v", c.name, code, got)
			}
		}
	}
	if t.Failed() {
		t.Logf("precision %d/%d, recall %d/%d", found, found+extra, found, found+missed)
	}
}

func TestCasebookEveryCauseCarriesEvidenceOrSaysWhatIsMissing(t *testing.T) {
	for _, c := range casebook() {
		res := Annotate(Diagnose(c.in), c.in, lognorm.Scrub)
		for _, cause := range res.Causes {
			if len(cause.Evidence) == 0 {
				t.Errorf("%s: %s has no evidence", c.name, cause.Code)
			}
			for _, e := range cause.Evidence {
				if e.Source == "" || e.Excerpt == "" {
					t.Errorf("%s: %s evidence lacks a source or fact: %+v", c.name, cause.Code, e)
				}
				if e.At.IsZero() && !slices.Contains(cause.Missing, "the time of some evidence was not recorded") {
					t.Errorf("%s: %s does not say its time is missing", c.name, cause.Code)
				}
			}
		}
	}
}

func TestAnnotateTimesAndSecrets(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	in := Input{
		RecentLogLines: []string{"boot", "Error: DATABASE_URL is not set, tried postgres://app:hunter2@db/x"},
		LogTimes:       []time.Time{at.Add(-time.Minute), at},
	}
	res := Annotate(Diagnose(in), in, lognorm.Scrub)
	if len(res.Causes) == 0 || !res.Causes[0].Evidence[0].At.Equal(at) {
		t.Fatalf("causes = %+v, want evidence at %v", res.Causes, at)
	}
	for _, c := range res.Causes {
		for _, e := range c.Evidence {
			if strings.Contains(e.Excerpt, "hunter2") {
				t.Fatalf("secret in evidence: %q", e.Excerpt)
			}
		}
	}
	bare := Annotate(Result{Causes: []Cause{{Code: CauseOOMKilled}}}, Input{}, lognorm.Scrub)
	if len(bare.Causes) != 0 {
		t.Fatalf("cause without evidence kept: %+v", bare.Causes)
	}
}

func TestApplyHostFacts(t *testing.T) {
	in := Input{Facts: Facts{HasExit: true, ExitCode: 137, ForcedStop: true, KernelFault: "I/O error on the data disk"}}
	// What a decider returns when the contract drops these facts.
	blind := Diagnose(Input{Facts: Facts{HasExit: true, ExitCode: 137}})
	res := ApplyHostFacts(blind, in)
	if got := codes(res.Causes); !slices.Equal(got, []string{CauseForcedStop, CauseKernelFault}) {
		t.Fatalf("causes = %v", got)
	}
	if res.Explanation != res.Causes[0].Explanation {
		t.Fatalf("headline still states the removed cause: %q", res.Explanation)
	}
}
