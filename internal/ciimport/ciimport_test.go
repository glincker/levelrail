package ciimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
)

func convert(t *testing.T, source, path string) (*Result, map[string]*pipeline.Definition) {
	t.Helper()
	res, err := Import(source, path, Options{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	defs := map[string]*pipeline.Definition{}
	for _, f := range res.Files {
		def, issues := pipeline.Validate(f.Data)
		if len(issues) > 0 {
			t.Fatalf("%s invalid: %v\n%s", f.Name, issues, f.Data)
		}
		defs[f.Name] = def
	}
	return res, defs
}

func wantRow(t *testing.T, res *Result, status Status, construct string) {
	t.Helper()
	for _, r := range res.Report.Rows {
		if r.Status == status && strings.Contains(r.Construct, construct) {
			if r.File == "" || r.Line < 1 {
				t.Errorf("row %q has no location: %+v", construct, r)
			}
			return
		}
	}
	t.Errorf("no %s row for %q in\n%s", status, construct, res.Report.Markdown())
}

func TestGitHubConvert(t *testing.T) {
	res, defs := convert(t, "github", "testdata/shop")
	def := defs["ci.yaml"]
	if def == nil {
		t.Fatalf("no ci.yaml: %s", res.Report.Markdown())
	}
	if def.On.Push == nil || def.On.Tag == nil || def.On.PullRequest == nil || def.On.Manual == nil {
		t.Errorf("triggers: %+v", def.On)
	}
	test := def.Jobs["test"]
	if test.Image != "golang:${{ matrix.go }}" && test.Image == "" {
		t.Errorf("image %q", test.Image)
	}
	if len(test.Matrix.Vars["go"]) != 2 {
		t.Errorf("matrix: %+v", test.Matrix)
	}
	if def.Jobs["deploy"].If != "success() && (ref == 'refs/heads/main')" {
		t.Errorf("if %q", def.Jobs["deploy"].If)
	}
	if def.Jobs["deploy"].Steps[0].Uses != pipeline.KindApproval {
		t.Errorf("environment should gate: %+v", def.Jobs["deploy"].Steps)
	}
	out := string(res.Files[0].Data)
	if strings.Contains(out, "hunter2") || strings.Contains(res.Report.Markdown(), "hunter2") {
		t.Error("literal credential copied")
	}
	if strings.Contains(out, "pull_request.title") {
		t.Error("unsupported expression kept")
	}
	wantRow(t, res, StatusUnsupported, "actions/setup-go")
	wantRow(t, res, StatusUnsupported, "permissions")
	wantRow(t, res, StatusMapped, "deploy.services.pg")
	wantRow(t, res, StatusPartial, "services.redis.ports")
	wantRow(t, res, StatusUnsupported, "services.redis.options")
	svcs := def.Jobs["deploy"].Services
	if len(svcs) != 2 || svcs[0].Name != "redis" || svcs[0].Image != "redis:7" || svcs[0].Health == nil || svcs[0].Health.Command != "redis-cli ping" || svcs[1].Env["POSTGRES_USER"] != "app" {
		t.Errorf("services: %+v", svcs)
	}
	wantRow(t, res, StatusMapped, "strategy.fail-fast")
	wantRow(t, res, StatusMapped, "strategy.max-parallel")
	if m := test.Matrix; m.FailFast || m.MaxParallel != 2 {
		t.Errorf("matrix limits: %+v", m)
	}
	wantRow(t, res, StatusUnsupported, "jobs.shared.uses")
	wantRow(t, res, StatusUnsupported, "run expression")
	wantRow(t, res, StatusMapped, "actions/checkout")
	wantRow(t, res, StatusPartial, "actions/cache")
	if got := strings.Join(res.Report.Secrets, ","); got != "API_TOKEN,DB_URL" {
		t.Errorf("secrets %q", got)
	}
}

func TestJenkinsConvert(t *testing.T) {
	res, defs := convert(t, "jenkins", "testdata/svc")
	def := defs["jenkinsfile.yaml"]
	if def == nil {
		t.Fatalf("no output: %s", res.Report.Markdown())
	}
	for _, j := range []string{"install", "lint", "audit", "release", "post-always", "post-failure"} {
		if def.Jobs[j] == nil {
			t.Fatalf("missing job %s: %v\n%s", j, def.JobOrder, res.Files[0].Data)
		}
	}
	first := def.Jobs["install"]
	if first.Image != "node:22" || first.Steps[0].Run != "npm ci" {
		t.Errorf("first job %+v", first)
	}
	if !strings.Contains(first.Steps[1].Run, "${{ inputs.TARGET }} ${NODE_ENV}") {
		t.Errorf("gstring %q", first.Steps[1].Run)
	}
	if def.Jobs["release"].Steps[0].Uses != pipeline.KindApproval || !strings.Contains(def.Jobs["release"].If, "branch == 'main'") {
		t.Errorf("release %+v", def.Jobs["release"])
	}
	for _, c := range []string{"@Library", "ansiColor", "junit", "script", "mail"} {
		wantRow(t, res, StatusUnsupported, c)
	}
	wantRow(t, res, StatusPartial, "credentials")
}

func TestHostileInput(t *testing.T) {
	deep := "pipeline {\n" + strings.Repeat("a {\n", 5000) + strings.Repeat("}\n", 5000) + "}\n"
	cases := []struct{ name, source, body string }{
		{"alias bomb", "github", "a: &a [x,x,x]\nb: &b [*a,*a,*a]\non: push\njobs: {}\n"},
		{"deep yaml", "github", "on: push\njobs: " + strings.Repeat("[", 500) + strings.Repeat("]", 500)},
		{"deep groovy", "jenkins", deep},
		{"scripted", "jenkins", "node { sh 'rm -rf /' }\n"},
		{"unterminated", "jenkins", "pipeline { agent any\n stages { stage('a') { steps { sh '''x\n"},
		{"not a mapping", "github", "- 1\n- 2\n"},
		{"binary", "jenkins", "\x00\x01\x02{{{"},
		{"too big", "github", "# " + strings.Repeat("x", 2<<20)},
	}
	for _, c := range cases {
		p := filepath.Join(t.TempDir(), "in.yml")
		if err := os.WriteFile(p, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := Import(c.source, p, Options{})
		if err != nil {
			continue
		}
		if len(res.Files) != 0 || res.Report.Counts()[StatusUnsupported] == 0 {
			t.Errorf("%s: produced %d files, report\n%s", c.name, len(res.Files), res.Report.Markdown())
		}
	}
}

func TestUnsafeTriggerFailsClosed(t *testing.T) {
	p := filepath.Join(t.TempDir(), "w.yml")
	body := "on:\n  push:\n    branches-ignore: [main]\n  pull_request_target:\njobs:\n  a:\n    runs-on: windows-latest\n    if: hashFiles('x') != ''\n    steps:\n      - run: dir\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	res, defs := convert(t, "github", p)
	def := defs["w.yaml"]
	if def.On.Push != nil || def.On.PullRequest != nil {
		t.Errorf("trigger broadened: %+v", def.On)
	}
	if def.Jobs["a"].If != "false" || !strings.Contains(def.Jobs["a"].Steps[0].Run, "exit 1") {
		t.Errorf("job not closed: %+v", def.Jobs["a"])
	}
	wantRow(t, res, StatusUnsupported, "pull_request_target")
}

func TestForgeSourcesDiscover(t *testing.T) {
	dir := t.TempDir()
	wf := filepath.Join(dir, ".forgejo", "workflows")
	if err := os.MkdirAll(wf, 0o750); err != nil {
		t.Fatal(err)
	}
	src := "name: ci\non: push\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"
	if err := os.WriteFile(filepath.Join(wf, "ci.yml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"forgejo", "gitea"} {
		res, err := Import(name, dir, Options{})
		if name == "gitea" {
			// No .gitea folder: it falls back to .github, which is absent here.
			if err == nil && len(res.Files) != 0 {
				t.Errorf("gitea should not read .forgejo: %d files", len(res.Files))
			}
			continue
		}
		if err != nil || len(res.Files) != 1 {
			t.Fatalf("%s: %v %+v", name, err, res)
		}
	}
}

func TestWoodpeckerConvert(t *testing.T) {
	res, defs := convert(t, "woodpecker", "testdata/wp")
	def := defs["ci.yaml"]
	if def == nil {
		t.Fatalf("no ci.yaml: %s", res.Report.Markdown())
	}
	if def.On.Push == nil || def.On.PullRequest == nil || def.On.Push.Branches[0] != "main" {
		t.Errorf("triggers: %+v", def.On)
	}
	build := def.Jobs["build"]
	if build == nil || build.Image != "golang:${{ matrix.GO }}" || len(build.Matrix.Vars["GO"]) != 2 || len(build.Services) != 1 {
		t.Fatalf("build job: %+v", build)
	}
	if len(build.Steps) != 2 || !strings.HasPrefix(build.Steps[0].Run, "set -e\ngo build") || build.Steps[0].Env["TOKEN"] != "${{ secrets.DEPLOY_TOKEN }}" {
		t.Errorf("build steps: %+v", build.Steps)
	}
	if !build.Steps[1].ContinueOnError {
		t.Error("failure: ignore not kept")
	}
	if !strings.Contains(def.Jobs["notify"].Steps[0].If, "failure()") {
		t.Errorf("status: %q", def.Jobs["notify"].Steps[0].If)
	}
	if got := strings.Join(res.Report.Secrets, ","); got != "DEPLOY_TOKEN" {
		t.Errorf("secrets %q", got)
	}
	wantRow(t, res, StatusUnsupported, "steps.publish")
	wantRow(t, res, StatusPartial, "steps.notify")
	wantRow(t, res, StatusMapped, "services.db")
}

func TestDroneConvert(t *testing.T) {
	res, defs := convert(t, "drone", "testdata/drone")
	def := defs["drone.yaml"]
	if def == nil {
		t.Fatalf("no output: %s", res.Report.Markdown())
	}
	if def.On.Push != nil || def.On.Tag != nil || def.On.Manual == nil {
		t.Errorf("an exclude filter must leave triggers off: %+v", def.On)
	}
	wantRow(t, res, StatusUnsupported, "when.branch")
	if strings.Contains(string(res.Files[0].Data), "hunter2") {
		t.Error("literal credential copied")
	}
	if got := strings.Join(res.Report.Secrets, ","); got != "NPM_TOKEN" {
		t.Errorf("secrets %q", got)
	}
	if def.Jobs["deploy"].Steps[0].If != "success() && ((branch == 'main') && (trigger == 'push'))" && !strings.Contains(def.Jobs["deploy"].Steps[0].If, "branch == 'main'") {
		t.Errorf("deploy if: %q", def.Jobs["deploy"].Steps[0].If)
	}
}

func TestForgeWorkflowDirPrecedence(t *testing.T) {
	cases := []struct {
		name   string
		source string
		dirs   []string
		want   string
	}{
		{"forgejo reads only .gitea", "forgejo", []string{".gitea"}, ".gitea"},
		{"forgejo prefers .forgejo over .gitea", "forgejo", []string{".gitea", ".forgejo", ".github"}, ".forgejo"},
		{"forgejo falls back to .github", "forgejo", []string{".github"}, ".github"},
		{"gitea prefers .gitea over .github", "gitea", []string{".github", ".gitea"}, ".gitea"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, d := range tc.dirs {
				wf := filepath.Join(dir, d, "workflows")
				if err := os.MkdirAll(wf, 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(wf, "ci.yml"), []byte("on: push\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			files, err := sources[tc.source].discover(dir)
			if err != nil || len(files) != 1 || files[0] != filepath.Join(dir, tc.want, "workflows", "ci.yml") {
				t.Fatalf("files = %v err=%v, want only %s", files, err, tc.want)
			}
		})
	}
}

func TestImportReportsLintRows(t *testing.T) {
	res, _ := convert(t, "drone", "testdata/drone")
	found := false
	for _, r := range res.Report.Rows {
		if strings.HasPrefix(r.Construct, "lint ") && strings.Contains(r.Note, "image-unpinned") {
			found = r.Status == StatusPartial
		}
	}
	if !found {
		t.Errorf("no lint row for the unpinned image: %s", res.Report.Markdown())
	}
}

func TestGitLabConvert(t *testing.T) {
	res, defs := convert(t, "gitlab", "testdata/gitlab")
	def := defs["gitlab-ci.yaml"]
	if def == nil {
		def = defs[".gitlab-ci.yaml"]
	}
	if def == nil {
		t.Fatalf("no output %v: %s", defs, res.Report.Markdown())
	}
	build, unit := def.Jobs["build"], def.Jobs["unit"]
	if build.Stage != "build" || len(build.Artifacts) != 1 || build.Artifacts[0] != "bin" || build.Image != "golang:1.23" {
		t.Errorf("build: %+v", build)
	}
	if unit.Needs[0] != "build" || len(unit.Services) != 1 || unit.Services[0].Name != "db" || !unit.ContinueOnError || len(unit.Finally) != 1 {
		t.Errorf("unit: %+v", unit)
	}
	if !strings.Contains(unit.Steps[0].Run, "echo start\ngo test") {
		t.Errorf("before_script not prepended: %q", unit.Steps[0].Run)
	}
	if got := def.Jobs["release"].If; got != "success() && ((trigger == 'tag' && !(branch == 'wip')))" {
		t.Errorf("release if: %q", got)
	}
	if def.Jobs["manual-deploy"].If != "false" || def.Jobs["odd"].If != "false" {
		t.Error("unsupported jobs must be disabled")
	}
	if def.Env["DEPLOY_TOKEN"] != "${{ secrets.DEPLOY_TOKEN }}" || def.Env["GOFLAGS"] == "" {
		t.Errorf("env: %+v", def.Env)
	}
	if strings.Contains(string(res.Files[0].Data), "abc123") {
		t.Error("literal credential copied")
	}
	wantRow(t, res, StatusUnsupported, "jobs.manual-deploy.when")
	wantRow(t, res, StatusUnsupported, "jobs.odd.extends")
	wantRow(t, res, StatusPartial, "jobs.unit.needs")
}

func TestGitHubRunnerLabelsAndActions(t *testing.T) {
	res, defs := convert(t, "github", "testdata/runners")
	def := defs["build.yaml"]
	if def == nil {
		t.Fatalf("no build.yaml: %s", res.Report.Markdown())
	}
	lint, test := def.Jobs["lint"], def.Jobs["test"]
	if lint.Image != "ubuntu:22.04" || len(lint.RunsOn) != 0 {
		t.Errorf("hosted runner: image %q runs_on %v", lint.Image, lint.RunsOn)
	}
	if len(test.RunsOn) != 1 || test.RunsOn[0] != "gpu" || len(test.Needs) != 1 || test.Needs[0] != "lint" {
		t.Errorf("a job with services keeps its labels: runs_on %v needs %v", test.RunsOn, test.Needs)
	}
	if gpu := def.Jobs["gpu"]; len(gpu.RunsOn) != 1 || gpu.RunsOn[0] != "gpu" {
		t.Errorf("self-hosted labels: %+v", gpu)
	}
	wantRow(t, res, StatusPartial, "test.runs-on")
	if len(test.Matrix.Vars["shard"]) != 2 || len(test.Services) != 1 || test.Services[0].Image != "postgres:16" {
		t.Errorf("matrix %+v services %+v", test.Matrix, test.Services)
	}
	if test.Steps[len(test.Steps)-1].Env["DB_HOST"] != "db" || def.Env["LOG_LEVEL"] != "info" {
		t.Errorf("env lost: %+v %+v", test.Steps, def.Env)
	}
	wantRow(t, res, StatusPartial, "lint.runs-on")
	wantRow(t, res, StatusPartial, "gpu.runs-on")
	wantRow(t, res, StatusUnsupported, "actions/setup-node@v4")
	wantRow(t, res, StatusUnsupported, "docker/setup-buildx-action@v3")
	wantRow(t, res, StatusMapped, "actions/checkout@v4")
	// Every uses: step that is not mapped must fail the converted job rather than pass silently.
	for _, name := range []string{"lint", "test"} {
		failing := 0
		for _, s := range def.Jobs[name].Steps {
			if strings.Contains(s.Run, "exit 1") {
				failing++
			}
		}
		if failing == 0 {
			t.Errorf("job %s has no failing placeholder for its unmapped actions", name)
		}
	}
}

// TestDocsGitHubExample keeps the import guide's workflow example converting cleanly.
func TestDocsGitHubExample(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "pipelines-import.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(raw), "```yaml\n# github-example\n")
	if !ok {
		t.Fatal("docs have no github-example block")
	}
	src, _, _ := strings.Cut(after, "```")
	dir := filepath.Join(t.TempDir(), ".github", "workflows")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // G703: dir is a t.TempDir path
	if err := os.WriteFile(filepath.Join(dir, "ci.yml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	res, defs := convert(t, "github", filepath.Dir(filepath.Dir(dir)))
	def := defs["ci.yaml"]
	if def == nil || len(def.Jobs["test"].RunsOn) != 1 || def.Jobs["test"].Needs[0] != "lint" {
		t.Fatalf("example did not convert as documented: %s", res.Report.Markdown())
	}
	wantRow(t, res, StatusMapped, "actions/checkout@v4")
	wantRow(t, res, StatusUnsupported, "actions/setup-node@v4")
	wantRow(t, res, StatusPartial, "test.runs-on")
}
