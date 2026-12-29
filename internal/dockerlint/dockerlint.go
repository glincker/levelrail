// Package dockerlint checks a Dockerfile for the handful of hints that most
// often cause production trouble and offers a safe patch where one exists.
package dockerlint

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Rule IDs and severities, shared by the API, CLI and UI.
const (
	RuleRootUser    = "root-user"
	RuleHealthcheck = "no-healthcheck"
	RuleMultiStage  = "single-stage-build"
	RuleDockerignor = "no-dockerignore"
	RuleFloatingTag = "floating-base-tag"
	RuleNpmInstall  = "npm-install"
	RuleNpmLockfile = "install-before-lockfile"
	RuleReleaseAge  = "no-minimum-release-age"

	SeverityWarn = "warn"
	SeverityInfo = "info"

	// NonRootUser is a numeric UID:GID so the patch works on images that ship no named user.
	NonRootUser = "65532:65532"
)

// Finding is one hint. Line is 1-based, 0 when it applies to the whole file.
type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Fixable  bool   `json:"fixable"`
}

// Result is the lint output plus the patched file and suggested .dockerignore.
type Result struct {
	Findings         []Finding `json:"findings"`
	FixedDockerfile  string    `json:"fixed_dockerfile"`
	DockerignoreHint string    `json:"dockerignore_suggestion,omitempty"`
}

type instruction struct {
	op   string
	args string
	line int
}

var buildCmd = regexp.MustCompile(`(?i)\b(npm (run )?build|yarn build|pnpm( run)? build|go build|cargo build|mvn |gradle |dotnet publish)\b`)

const dockerignoreSuggestion = ".git\nnode_modules\n.env\n.env.*\n*.log\nDockerfile\n.dockerignore\n"

func parse(src string) []instruction {
	var out []instruction
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		start := i + 1
		raw := strings.TrimSpace(lines[i])
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		for strings.HasSuffix(raw, "\\") && i+1 < len(lines) {
			i++
			next := strings.TrimSpace(lines[i])
			if strings.HasPrefix(next, "#") {
				continue
			}
			raw = strings.TrimSpace(strings.TrimSuffix(raw, "\\")) + " " + next
		}
		raw = strings.TrimSpace(strings.TrimSuffix(raw, "\\"))
		op, args, _ := strings.Cut(raw, " ")
		out = append(out, instruction{op: strings.ToUpper(op), args: strings.TrimSpace(args), line: start})
	}
	return out
}

func baseRef(args string) (ref, stage string) {
	fields := strings.Fields(args)
	for len(fields) > 0 && strings.HasPrefix(fields[0], "--") {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return "", ""
	}
	ref = fields[0]
	if len(fields) >= 3 && strings.EqualFold(fields[1], "as") {
		stage = strings.ToLower(fields[2])
	}
	return ref, stage
}

func floatingTag(ref string, stages map[string]bool) bool {
	lower := strings.ToLower(ref)
	if ref == "" || lower == "scratch" || stages[lower] || strings.Contains(ref, "@") || strings.Contains(ref, "$") {
		return false
	}
	last := ref[strings.LastIndex(ref, "/")+1:]
	_, tag, hasTag := strings.Cut(last, ":")
	return !hasTag || tag == "latest"
}

func isRoot(user string) bool {
	name, _, _ := strings.Cut(user, ":")
	return name == "" || name == "root" || name == "0"
}

// Lint inspects dockerfile. hasDockerignore says whether the build context ships a .dockerignore.
func Lint(dockerfile string, hasDockerignore bool, opts ...Options) Result {
	ins := parse(dockerfile)
	minAge := 0
	for _, o := range opts {
		minAge = o.MinReleaseAgeDays
	}
	res := Result{Findings: []Finding{}, FixedDockerfile: dockerfile}

	var froms []int
	stages := map[string]bool{}
	for i, in := range ins {
		if in.op != "FROM" {
			continue
		}
		froms = append(froms, i)
		ref, stage := baseRef(in.args)
		if floatingTag(ref, stages) {
			res.Findings = append(res.Findings, Finding{Rule: RuleFloatingTag, Severity: SeverityWarn, Line: in.line,
				Message: "Base image " + ref + " has no pinned tag, so builds change without notice. Pin a version tag or digest."})
		}
		if stage != "" {
			stages[stage] = true
		}
	}
	if len(froms) == 0 {
		return res
	}
	res.Findings = append(res.Findings, npmFindings(ins)...)
	res.Findings = append(res.Findings, releaseAgeFindings(ins, minAge)...)

	final := ins[froms[len(froms)-1]:]
	user, hasHealth, lastEntry := "", false, -1
	for _, in := range final {
		switch in.op {
		case "USER":
			if f := strings.Fields(in.args); len(f) > 0 {
				user = strings.ToLower(f[0])
			}
		case "HEALTHCHECK":
			hasHealth = !strings.HasPrefix(strings.ToUpper(in.args), "NONE")
		case "CMD", "ENTRYPOINT":
			lastEntry = in.line
		}
	}

	if isRoot(user) {
		res.Findings = append(res.Findings, Finding{Rule: RuleRootUser, Severity: SeverityWarn, Line: final[0].line,
			Message: "The final image runs as root. A compromise of the app then owns the container. Add a non-root USER.", Fixable: true})
		res.FixedDockerfile = insertUser(dockerfile, lastEntry)
	}
	if !hasHealth {
		res.Findings = append(res.Findings, Finding{Rule: RuleHealthcheck, Severity: SeverityInfo,
			Message: "No HEALTHCHECK. Set an app health path in the app settings, or add a HEALTHCHECK so the platform can tell a hung process from a healthy one."})
	}
	if len(froms) == 1 {
		for _, in := range ins {
			if in.op == "RUN" && buildCmd.MatchString(in.args) {
				res.Findings = append(res.Findings, Finding{Rule: RuleMultiStage, Severity: SeverityInfo, Line: in.line,
					Message: "Build tools run in the same stage that ships. A multi-stage build keeps compilers and caches out of the final image."})
				break
			}
		}
	}
	if !hasDockerignore {
		res.Findings = append(res.Findings, Finding{Rule: RuleDockerignor, Severity: SeverityWarn,
			Message: "No .dockerignore. The whole context, including .git and .env files, is sent to the builder and can end up in layers.", Fixable: true})
		res.DockerignoreHint = dockerignoreSuggestion
	}
	return res
}

var (
	npmInstallCmd = regexp.MustCompile(`\bnpm(\s+)(install|i)(\s|$|[;&|"\]])`)
	shellSplit    = regexp.MustCompile(`&&|\|\||;|\|`)
	lockfiles     = []string{"package-lock.json", "npm-shrinkwrap.json"}
)

// installsFromManifest reports an npm install of the whole project, the form npm ci replaces.
func installsFromManifest(run string) bool {
	clean := strings.NewReplacer("[", " ", "]", " ", `"`, " ", ",", " ").Replace(run)
	for _, seg := range shellSplit.Split(clean, -1) {
		f := strings.Fields(seg)
		for len(f) > 0 && (strings.HasPrefix(f[0], "--") || strings.Contains(f[0], "=")) {
			f = f[1:]
		}
		if len(f) < 2 || f[0] != "npm" || (f[1] != "install" && f[1] != "i") {
			continue
		}
		if wholeProject(f[2:]) {
			return true
		}
	}
	return false
}

// wholeProject is false for global installs and for installs naming a package.
func wholeProject(args []string) bool {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-g" || a == "--global" || a == "--location=global":
			return false
		case a == "--prefix" || a == "--registry" || a == "--cache":
			i++
		case strings.HasPrefix(a, "-") || strings.Contains(a, ">"):
		default:
			return false
		}
	}
	return true
}

// copiesLockfile errs on the side of true: a whole directory may hold the lockfile.
func copiesLockfile(args string) bool {
	clean := strings.NewReplacer("[", " ", "]", " ", `"`, " ", ",", " ").Replace(args)
	var f []string
	for _, a := range strings.Fields(clean) {
		if !strings.HasPrefix(a, "--") {
			f = append(f, a)
		}
	}
	if len(f) < 2 {
		return false
	}
	for _, src := range f[:len(f)-1] {
		if src == "." || strings.HasSuffix(src, "/") {
			return true
		}
		base := path.Base(src)
		if slices.ContainsFunc(lockfiles, func(name string) bool {
			ok, err := path.Match(base, name)
			return err == nil && ok
		}) {
			return true
		}
	}
	return false
}

func npmFindings(ins []instruction) []Finding {
	var out []Finding
	stages := map[string]bool{}
	stage, hasLock := "", false
	for _, in := range ins {
		switch in.op {
		case "FROM":
			ref, name := baseRef(in.args)
			hasLock, stage = stages[strings.ToLower(ref)], name
		case "COPY", "ADD":
			hasLock = hasLock || copiesLockfile(in.args)
		case "RUN":
			if !installsFromManifest(in.args) {
				continue
			}
			fixed := npmInstallCmd.ReplaceAllString(in.args, "npm${1}ci${3}")
			out = append(out, Finding{Rule: RuleNpmInstall, Severity: SeverityInfo, Line: in.line,
				Message: "npm install can change the dependency versions during a build. npm ci installs exactly what the lockfile says. Replace with: RUN " + fixed})
			if !hasLock && !slices.ContainsFunc(lockfiles, func(n string) bool { return strings.Contains(in.args, n) }) {
				out = append(out, Finding{Rule: RuleNpmLockfile, Severity: SeverityWarn, Line: in.line,
					Message: "Dependencies are installed before any lockfile is copied, so versions are resolved fresh on every build. Add this line first: COPY package.json package-lock.json ./"})
			}
		}
		if stage != "" {
			stages[stage] = hasLock
		}
	}
	return out
}

func insertUser(src string, beforeLine int) string {
	lines := strings.Split(src, "\n")
	stmt := "USER " + NonRootUser
	if beforeLine < 1 || beforeLine > len(lines) {
		return strings.TrimRight(src, "\n") + "\n" + stmt + "\n"
	}
	idx := beforeLine - 1
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:idx]...)
	out = append(out, stmt)
	out = append(out, lines[idx:]...)
	return strings.Join(out, "\n")
}
