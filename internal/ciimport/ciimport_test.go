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
	wantRow(t, res, StatusUnsupported, "services")
	wantRow(t, res, StatusUnsupported, "fail-fast")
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
