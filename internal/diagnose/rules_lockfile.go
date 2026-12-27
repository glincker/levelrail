package diagnose

import "regexp"

// Each pattern is the tool's own frozen-install refusal, so a registry outage never matches.
var lockfileRes = []struct {
	re      *regexp.Regexp
	manager string
	command string
}{
	{regexp.MustCompile(`can only install packages when your package\.json and package-lock\.json`), "npm", "npm install"},
	{regexp.MustCompile(`ERR_PNPM_OUTDATED_LOCKFILE`), "pnpm", "pnpm install"},
	{regexp.MustCompile(`Your lockfile needs to be updated, but yarn was run with .--frozen-lockfile|YN0028\b.*lockfile would have been (?:modified|created)`), "yarn", "yarn install"},
	{regexp.MustCompile(`lockfile had changes, but lockfile is frozen`), "bun", "bun install"},
	{regexp.MustCompile(`pyproject\.toml changed significantly since poetry\.lock was last generated`), "poetry", "poetry lock"},
}

func ruleLockfile(_ Input, lines []line) *Cause {
	// ref: 6b07e7d425f5
	for _, d := range lockfileRes {
		l, _, ok := firstMatch(lines, d.re)
		if !ok {
			continue
		}
		return &Cause{
			Code:        CauseLockfileOutdated,
			Title:       "The " + d.manager + " lockfile is out of date",
			Explanation: "The build installs exactly what the " + d.manager + " lockfile lists, and it no longer matches the project's dependencies.",
			Confidence:  ConfidenceHigh,
			Evidence:    []Signal{evidence(l)},
			Fixes: []Fix{{
				Label: "Update the lockfile and push it",
				Kind:  FixManual,
				Hint:  "Run `" + d.command + "` locally, commit the updated lockfile and deploy again.",
			}},
		}
	}
	return nil
}
