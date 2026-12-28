package appwizard

import (
	"encoding/json"
	"regexp"
	"strings"
)

// TestPlan is how to run a repository's tests in one container.
type TestPlan struct {
	Ecosystem string   `json:"ecosystem"`
	Image     string   `json:"image"`
	Commands  []string `json:"commands"`
	// Evidence is the file that showed the repository has tests.
	Evidence string `json:"evidence"`
}

// ReadFileFunc returns a repository file relative to the app's directory.
type ReadFileFunc func(name string) (string, bool)

var (
	goDirectiveRe = regexp.MustCompile(`(?m)^go (\d+\.\d+)`)
	nodeMajorRe   = regexp.MustCompile(`^v?(\d{2})\b`)
	makeTestRe    = regexp.MustCompile(`(?m)^test\s*:([^=]|$)`)
	pytestRe      = regexp.MustCompile(`(?mi)(^\s*pytest\b|\[tool\.pytest|["']pytest[\s"'>=~\[])`)
)

// DetectTestGate finds the test command a repository already declares. It never
// invents one: without evidence of tests it reports false.
func DetectTestGate(read ReadFileFunc) (TestPlan, bool) {
	// ref: a401cb54dd52
	for _, detect := range []func(ReadFileFunc) (TestPlan, bool){
		detectNodeTests, detectGoTests, detectRustTests, detectPythonTests,
		detectRubyTests, detectPHPTests, detectMakeTests,
	} {
		if p, ok := detect(read); ok {
			return p, true
		}
	}
	return TestPlan{}, false
}

func has(read ReadFileFunc, name string) bool {
	_, ok := read(name)
	return ok
}

func scriptsTest(read ReadFileFunc, name string) string {
	text, ok := read(name)
	if !ok {
		return ""
	}
	var pkg struct {
		Scripts map[string]any `json:"scripts"`
	}
	if json.Unmarshal([]byte(text), &pkg) != nil {
		return ""
	}
	switch v := pkg.Scripts["test"].(type) {
	case string:
		return v
	case []any:
		if len(v) > 0 {
			return "composer"
		}
	}
	return ""
}

func detectNodeTests(read ReadFileFunc) (TestPlan, bool) {
	script := scriptsTest(read, "package.json")
	if script == "" || strings.Contains(script, "no test specified") {
		return TestPlan{}, false
	}
	major := "22"
	if v, ok := read(".nvmrc"); ok {
		if m := nodeMajorRe.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
			major = m[1]
		}
	}
	p := TestPlan{Ecosystem: "node", Image: "node:" + major, Evidence: "package.json"}
	switch {
	case has(read, "pnpm-lock.yaml"):
		p.Commands = []string{"corepack enable", "pnpm install --frozen-lockfile", "pnpm test"}
	case has(read, "yarn.lock"):
		p.Commands = []string{"corepack enable", "yarn install --frozen-lockfile", "yarn test"}
	case has(read, "bun.lockb"), has(read, "bun.lock"):
		p.Image, p.Commands = "oven/bun:1", []string{"bun install --frozen-lockfile", "bun run test"}
	case has(read, "package-lock.json"):
		p.Commands = []string{"npm ci", "npm test"}
	default:
		p.Commands = []string{"npm install", "npm test"}
	}
	return p, true
}

func detectGoTests(read ReadFileFunc) (TestPlan, bool) {
	text, ok := read("go.mod")
	if !ok {
		return TestPlan{}, false
	}
	image := "golang:1"
	if m := goDirectiveRe.FindStringSubmatch(text); m != nil {
		image = "golang:" + m[1]
	}
	return TestPlan{Ecosystem: "go", Image: image, Commands: []string{"go test ./..."}, Evidence: "go.mod"}, true
}

func detectRustTests(read ReadFileFunc) (TestPlan, bool) {
	if !has(read, "Cargo.toml") {
		return TestPlan{}, false
	}
	return TestPlan{Ecosystem: "rust", Image: "rust:1", Commands: []string{"cargo test"}, Evidence: "Cargo.toml"}, true
}

func detectPythonTests(read ReadFileFunc) (TestPlan, bool) {
	evidence := ""
	for _, f := range []string{"pytest.ini", "pyproject.toml", "requirements-dev.txt", "requirements.txt"} {
		if text, ok := read(f); ok && (f == "pytest.ini" || pytestRe.MatchString(text)) {
			evidence = f
			break
		}
	}
	if evidence == "" {
		return TestPlan{}, false
	}
	var cmds []string
	for _, f := range []string{"requirements.txt", "requirements-dev.txt"} {
		if has(read, f) {
			cmds = append(cmds, "pip install -r "+f)
		}
	}
	if len(cmds) == 0 && has(read, "pyproject.toml") {
		cmds = append(cmds, "pip install .")
	}
	cmds = append(cmds, "pip install pytest", "pytest")
	return TestPlan{Ecosystem: "python", Image: "python:3", Commands: cmds, Evidence: evidence}, true
}

func detectRubyTests(read ReadFileFunc) (TestPlan, bool) {
	gemfile, ok := read("Gemfile")
	if !ok || !strings.Contains(gemfile, "rspec") {
		return TestPlan{}, false
	}
	return TestPlan{Ecosystem: "ruby", Image: "ruby:3", Commands: []string{"bundle install", "bundle exec rspec"}, Evidence: "Gemfile"}, true
}

func detectPHPTests(read ReadFileFunc) (TestPlan, bool) {
	if scriptsTest(read, "composer.json") == "" {
		return TestPlan{}, false
	}
	return TestPlan{Ecosystem: "php", Image: "composer:2", Commands: []string{"composer install --no-interaction", "composer test"}, Evidence: "composer.json"}, true
}

func detectMakeTests(read ReadFileFunc) (TestPlan, bool) {
	text, ok := read("Makefile")
	if !ok || !makeTestRe.MatchString(text) {
		return TestPlan{}, false
	}
	return TestPlan{Ecosystem: "make", Image: "buildpack-deps:bookworm", Commands: []string{"make test"}, Evidence: "Makefile"}, true
}
