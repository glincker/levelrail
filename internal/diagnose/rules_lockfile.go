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

// Only the resolvers' own error lines match, so npm's ERESOLVE override warnings never do.
var dependencyConflictRes = []struct {
	refused *regexp.Regexp
	detail  []*regexp.Regexp
	manager string
	hint    string
}{
	{
		regexp.MustCompile(`npm (?:ERR!|error) (?:code )?ERESOLVE|ERESOLVE (?:unable to resolve dependency tree|could not resolve)`),
		[]*regexp.Regexp{regexp.MustCompile(`npm (?:ERR!|error)\s+(?:peer|peerOptional) \S+ from \S+`)},
		"npm", "Peer dependency conflict. Fix the versions, or install with --legacy-peer-deps.",
	},
	{
		regexp.MustCompile(`ResolutionImpossible`),
		[]*regexp.Regexp{regexp.MustCompile(`\S+ \S+ depends on \S+`), regexp.MustCompile(`Cannot install .+`)},
		"pip", "Change the pinned versions in your requirements so they agree.",
	},
}

func ruleDependencyConflict(_ Input, lines []line) *Cause {
	for _, d := range dependencyConflictRes {
		l, _, ok := firstMatch(lines, d.refused)
		if !ok {
			continue
		}
		for _, re := range d.detail {
			if detail, _, found := firstMatch(lines, re); found {
				l = detail
				break
			}
		}
		return &Cause{
			Code:        CauseDependencyConflict,
			Title:       "Two packages need conflicting versions",
			Explanation: "The " + d.manager + " install cannot find one set of versions that satisfies every package.",
			Confidence:  ConfidenceHigh,
			Evidence:    []Signal{evidence(l)},
			Fixes:       []Fix{{Label: "Resolve the version conflict", Kind: FixManual, Hint: d.hint}},
		}
	}
	return nil
}
