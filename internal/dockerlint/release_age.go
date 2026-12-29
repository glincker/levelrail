package dockerlint

import (
	"fmt"
	"slices"
	"strings"
)

// Options are the server settings the lint depends on.
type Options struct {
	// MinReleaseAgeDays turns the release age hint on; 0 leaves it off.
	MinReleaseAgeDays int
}

const minutesPerDay = 24 * 60

type ageGate struct {
	manager string
	// markers found in a RUN, ENV, ARG or COPY line mean an age limit is, or may be, set.
	markers []string
	fix     func(days int) string
}

var ageGates = []ageGate{
	{"npm", []string{"min-release-age", "min_release_age", ".npmrc"}, func(d int) string {
		return fmt.Sprintf("ENV npm_config_min_release_age=%d", d)
	}},
	{"pnpm", []string{"minimum-release-age", "minimumReleaseAge", "pnpm-workspace.yaml"}, func(d int) string {
		return fmt.Sprintf("minimumReleaseAge: %d in pnpm-workspace.yaml, copied before the install", d*minutesPerDay)
	}},
	{"uv", []string{"exclude-newer", "EXCLUDE_NEWER", "uv.toml"}, func(d int) string {
		return fmt.Sprintf(`ENV UV_EXCLUDE_NEWER="%d days"`, d)
	}},
}

// resolvesFresh names the package manager when a command may pick versions no lockfile fixed.
func resolvesFresh(cmd []string) string {
	// ref: 0dffa2851b50
	if len(cmd) < 2 {
		return ""
	}
	has := func(flags ...string) bool {
		return slices.ContainsFunc(cmd, func(a string) bool { return slices.Contains(flags, a) })
	}
	switch cmd[0] {
	case "npm":
		if slices.Contains([]string{"install", "i", "add"}, cmd[1]) {
			return "npm"
		}
	case "pnpm":
		if cmd[1] == "add" || ((cmd[1] == "install" || cmd[1] == "i") && !has("--frozen-lockfile")) {
			return "pnpm"
		}
	case "uv":
		if cmd[1] == "add" || (cmd[1] == "sync" && !has("--frozen", "--locked")) ||
			(cmd[1] == "pip" && len(cmd) > 2 && cmd[2] == "install") {
			return "uv"
		}
	}
	return ""
}

func releaseAgeFindings(ins []instruction, days int) []Finding {
	if days <= 0 {
		return nil
	}
	var out []Finding
	stages := map[string]string{}
	stage, seen := "", ""
	for _, in := range ins {
		switch in.op {
		case "FROM":
			ref, name := baseRef(in.args)
			seen, stage = stages[strings.ToLower(ref)], name
		case "ENV", "ARG", "COPY", "ADD":
			seen += " " + in.args
		case "RUN":
			seen += " " + in.args
			clean := strings.NewReplacer("[", " ", "]", " ", `"`, " ", ",", " ").Replace(in.args)
			for _, seg := range shellSplit.Split(clean, -1) {
				f := strings.Fields(seg)
				for len(f) > 0 && (strings.HasPrefix(f[0], "--") || strings.Contains(f[0], "=")) {
					f = f[1:]
				}
				manager := resolvesFresh(f)
				i := slices.IndexFunc(ageGates, func(g ageGate) bool { return g.manager == manager })
				if i < 0 || slices.ContainsFunc(ageGates[i].markers, func(m string) bool { return strings.Contains(seen, m) }) {
					continue
				}
				out = append(out, Finding{Rule: RuleReleaseAge, Severity: SeverityWarn, Line: in.line,
					Message: fmt.Sprintf("%s can install a package published hours ago, before a bad release is noticed. Require a minimum age of %d days: %s", manager, days, ageGates[i].fix(days))})
			}
		}
		if stage != "" {
			stages[stage] = seen
		}
	}
	return out
}
