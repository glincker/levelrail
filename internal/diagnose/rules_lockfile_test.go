package diagnose

import (
	"strings"
	"testing"
)

func TestLockfile(t *testing.T) {
	tests := []struct{ name, log, command string }{
		{"npm", "npm error `npm ci` can only install packages when your package.json and package-lock.json or npm-shrinkwrap.json are in sync.", "npm install"},
		{"pnpm", ` ERR_PNPM_OUTDATED_LOCKFILE  Cannot install with "frozen-lockfile" because pnpm-lock.yaml is not up to date`, "pnpm install"},
		{"yarn classic", "error Your lockfile needs to be updated, but yarn was run with `--frozen-lockfile`.", "yarn install"},
		{"yarn berry", "YN0028: The lockfile would have been modified by this install, which is explicitly forbidden.", "yarn install"},
		{"bun", "error: lockfile had changes, but lockfile is frozen", "bun install"},
		{"poetry", "pyproject.toml changed significantly since poetry.lock was last generated. Run `poetry lock` to fix the lock file.", "poetry lock"},
		{"registry outage", "npm error code ETIMEDOUT fetching https://registry.npmjs.org/react", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(Input{RecentLogLines: logs(tc.log), Facts: Facts{BuildFailed: true}})
			got := len(causes) > 0 && causes[0].Code == CauseLockfileOutdated
			if got != (tc.command != "") {
				t.Fatalf("causes = %v", codes(causes))
			}
			if got && !strings.Contains(causes[0].Fixes[0].Hint, "`"+tc.command+"`") {
				t.Errorf("hint = %q, want %q", causes[0].Fixes[0].Hint, tc.command)
			}
		})
	}
}

func TestDependencyConflict(t *testing.T) {
	cases := []struct{ name, log, evidence string }{
		{"npm", "npm error code ERESOLVE\nnpm error Could not resolve dependency:\nnpm error peer react@\"^17.0.0\" from some-lib@1.0.0", "some-lib@1.0.0"},
		{"pip", "The conflict is caused by:\n    requests 2.20.0 depends on urllib3<1.25\nERROR: ResolutionImpossible: for help visit", "depends on urllib3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ruleDependencyConflict(Input{}, Input{RecentLogLines: logs(c.log)}.lines())
			if got == nil || got.Code != CauseDependencyConflict || !strings.Contains(got.Evidence[0].Excerpt, c.evidence) {
				t.Fatalf("cause = %+v, want %s naming %q", got, CauseDependencyConflict, c.evidence)
			}
		})
	}
	warn := Input{RecentLogLines: logs("npm warn ERESOLVE overriding peer dependency")}.lines()
	if ruleDependencyConflict(Input{}, warn) != nil {
		t.Error("an override warning is not a conflict")
	}
}
