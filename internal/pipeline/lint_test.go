package pipeline

import "testing"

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
