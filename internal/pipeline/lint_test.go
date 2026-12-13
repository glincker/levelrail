package pipeline

import (
	"strings"
	"testing"
)

func TestLintRulesAndSeverity(t *testing.T) {
	_, errs := Validate([]byte("version: 1\njobs:\n  t:\n    needs: [nope]\n    steps:\n      - run: echo hi\n"))
	if len(errs) == 0 || errs[0].Severity != SeverityError || errs[0].Rule != "jobs.*.needs.*" {
		t.Fatalf("error issue: %+v", errs)
	}
	def, issues := Lint([]byte("version: 1\nname: ci\njobs:\n  t:\n    image: node:latest\n    services:\n      - name: db\n        image: postgres:16\n    steps:\n      - run: echo hi\n        env:\n          DB_PASSWORD: hunter2\n          NAME: ok\n"))
	if def == nil || HasErrors(issues) || len(issues) != 2 {
		t.Fatalf("lint: %+v", issues)
	}
	if issues[0].Rule != RuleImageUnpinned || issues[1].Rule != RuleLiteralSecret || issues[1].Line == 0 {
		t.Errorf("warnings: %+v", issues)
	}
}

func TestUnpinnedImage(t *testing.T) {
	for img, want := range map[string]bool{
		"alpine": true, "alpine:latest": true, "alpine:3": false, "ghcr.io/a/b": true, "localhost:5000/a": true,
		"localhost:5000/a:1": false, "a@sha256:abc": false, "${{ matrix.v }}": false, "": false,
	} {
		if got := unpinnedImage(img); got != want {
			t.Errorf("%q: got %v", img, got)
		}
	}
}

func TestLintDeployWithoutEnvironment(t *testing.T) {
	deploy := "version: 1\njobs:\n  ship:\n    steps:\n      - uses: deploy\n        with: { service: web }\n"
	_, issues := Lint([]byte(deploy))
	if len(issues) != 1 || issues[0].Rule != RuleNoEnvironment || issues[0].Severity != SeverityWarning {
		t.Fatalf("issues = %+v", issues)
	}
	_, issues = Lint([]byte(strings.Replace(deploy, "  ship:\n", "  ship:\n    environment: production\n", 1)))
	if len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
}
