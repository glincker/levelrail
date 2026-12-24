package pipeline

import (
	"strings"
	"testing"
)

func TestNestedTemplatesExpandAndStayPrivileged(t *testing.T) {
	def, err := Parse([]byte(`
templates:
  outer:
    params: [db]
    steps:
      - uses: template/inner
        with: {target: "${{ inputs.db }}"}
  inner:
    params: [target]
    steps:
      - uses: backup
        with: {database: "${{ inputs.target }}"}
      - uses: run-job
        with: {app: other, command: ls}
jobs:
  a:
    steps:
      - uses: template/outer
        with: {db: payroll}
`))
	if err != nil {
		t.Fatal(err)
	}
	got := PrivilegedSteps(def, "web")
	apps, dbs := got.JobApps, got.Databases
	if strings.Join(apps, ",") != "other" || strings.Join(dbs, ",") != "payroll" {
		t.Fatalf("privileged = %v %v", apps, dbs)
	}
}

func TestNestedTemplateLimits(t *testing.T) {
	job := "jobs:\n  a:\n    steps:\n      - uses: template/a\n"
	for name, tc := range map[string]struct{ env, val, templates, want string }{
		"cycle":         {templates: "  a:\n    steps: [{uses: template/b}]\n  b:\n    steps: [{uses: template/a}]\n", want: "cycle"},
		"unused cycle":  {templates: "  a:\n    steps: [{run: ls}]\n  b:\n    steps: [{uses: template/b}]\n", want: "cycle"},
		"depth":         {env: envTemplateDepth, val: "1", templates: "  a:\n    steps: [{uses: template/b}]\n  b:\n    steps: [{run: ls}]\n", want: "depth"},
		"steps":         {env: envTemplateSteps, val: "3", templates: "  a:\n    steps: [{uses: template/b}, {uses: template/b}]\n  b:\n    steps: [{run: ls}, {run: ls}]\n", want: "expanded steps"},
		"literal bytes": {env: envTemplateBytes, val: "64", templates: "  a:\n    steps: [{uses: template/b}, {uses: template/b}]\n  b:\n    steps: [{run: " + strings.Repeat("y", 40) + "}]\n", want: "expanded size"},
		"bytes":         {env: envTemplateBytes, val: "64", templates: "  a:\n    steps: [{uses: template/b, with: {p: " + strings.Repeat("x", 40) + "}}]\n  b:\n    params: [p]\n    steps: [{run: \"${{ inputs.p }}${{ inputs.p }}\"}]\n", want: "expanded size"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv(tc.env, tc.val)
			}
			_, err := Parse([]byte("templates:\n" + tc.templates + job))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
