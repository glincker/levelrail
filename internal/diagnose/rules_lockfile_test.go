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
