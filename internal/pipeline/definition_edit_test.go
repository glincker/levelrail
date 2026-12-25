package pipeline

import (
	"reflect"
	"strings"
	"testing"
)

const editBase = `# release file
version: 1
name: demo
on:
  manual: {}
stages: [test, ship]
jobs:
  test:
    stage: test
    image: node:22 # pinned
    steps:
      - run: npm ci
      # the suite
      - run: npm test

  build:
    stage: test
    image: node:22
    needs:
      - test # first
    steps:
      - run: make
  ship:
    stage: ship
    needs: [build]
    steps:
      - uses: deploy
`

func TestApplyEdits(t *testing.T) {
	cases := []struct {
		name string
		ops  []EditOp
		want []string
		gone []string
		err  string
	}{
		{name: "add job", ops: []EditOp{{Op: OpAddJob, Job: "lint", Stage: "test", Needs: []string{"test"}}},
			want: []string{"  lint:\n    stage: test\n    needs: [test]\n    image: alpine:3.20\n    steps:\n      - run: "}},
		{name: "remove job", ops: []EditOp{{Op: OpRemoveJob, Job: "build"}}, want: []string{"# release file", "  test:\n"}, gone: []string{"build", "needs:"}},
		{name: "rename job", ops: []EditOp{{Op: OpRenameJob, Job: "test", To: "unit"}}, want: []string{"  unit:\n", "- unit # first", "stages: [test, ship]"}},
		{name: "rename in flow needs", ops: []EditOp{{Op: OpRenameJob, Job: "build", To: "compile"}}, want: []string{"needs: [compile]"}},
		{name: "add need to flow", ops: []EditOp{{Op: OpAddNeed, Job: "ship", Need: "test"}}, want: []string{"needs: [build, test]"}},
		{name: "add need to new key", ops: []EditOp{{Op: OpRemoveNeed, Job: "build", Need: "test"}, {Op: OpAddNeed, Job: "test", Need: "build"}},
			want: []string{"    stage: test\n    needs: [build]\n    image: node:22 # pinned"}},
		{name: "cycle", ops: []EditOp{{Op: OpAddNeed, Job: "test", Need: "ship"}}, err: "cycle"},
		{name: "unknown need", ops: []EditOp{{Op: OpAddNeed, Job: "test", Need: "nope"}}, err: `unknown job "nope"`},
		{name: "unknown job", ops: []EditOp{{Op: OpRemoveJob, Job: "nope"}}, err: "unknown job"},
		{name: "remove missing need", ops: []EditOp{{Op: OpRemoveNeed, Job: "ship", Need: "test"}}, err: "does not need"},
		{name: "set stage", ops: []EditOp{{Op: OpSetStage, Job: "build", Stage: "ship"}}, want: []string{"  build:\n    stage: ship\n"}},
		{name: "unlisted stage", ops: []EditOp{{Op: OpSetStage, Job: "build", Stage: "nope"}}, err: "not listed"},
		{name: "place on a server", ops: []EditOp{{Op: OpSetPlacement, Job: "build", Node: "n1"}}, want: []string{"    node: n1\n", "- test # first"}},
		{name: "labels replace a server", ops: []EditOp{{Op: OpSetPlacement, Job: "build", Node: "n1"}, {Op: OpSetPlacement, Job: "build", RunsOn: []string{"gpu", "arch=arm64"}}},
			want: []string{"runs_on: [gpu, arch=arm64]"}, gone: []string{"node: n1"}},
		{name: "clear placement", ops: []EditOp{{Op: OpSetPlacement, Job: "build", RunsOn: []string{"gpu"}}, {Op: OpSetPlacement, Job: "build"}}, gone: []string{"runs_on"}},
		{name: "server and labels", ops: []EditOp{{Op: OpSetPlacement, Job: "build", Node: "n1", RunsOn: []string{"gpu"}}}, err: "not both"},
		{name: "bad label", ops: []EditOp{{Op: OpSetPlacement, Job: "build", RunsOn: []string{"Bad Label"}}}, err: "runs_on"},
		{name: "add step", ops: []EditOp{{Op: OpAddStep, Job: "test", Run: "npm run lint"}}, want: []string{"- run: npm test\n      - run: npm run lint\n\n  build:"}},
		{name: "add step without image", ops: []EditOp{{Op: OpAddStep, Job: "ship", Run: "ls"}}, err: "image is required"},
		{name: "remove step", ops: []EditOp{{Op: OpRemoveStep, Job: "test", Index: 1}}, gone: []string{"npm test", "the suite"}},
		{name: "remove last step", ops: []EditOp{{Op: OpRemoveStep, Job: "ship"}}, err: "at least one step"},
		{name: "move step", ops: []EditOp{{Op: OpMoveStep, Job: "test", Index: 1, Dest: 0}}, want: []string{"      # the suite\n      - run: npm test\n      - run: npm ci\n"}},
		{name: "move out of range", ops: []EditOp{{Op: OpMoveStep, Job: "test", Dest: 9}}, err: "no step"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := ApplyEdits([]byte(editBase), c.ops)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(string(out), w) {
					t.Errorf("missing %q in:\n%s", w, out)
				}
			}
			for _, g := range c.gone {
				if strings.Contains(string(out), g) {
					t.Errorf("still has %q in:\n%s", g, out)
				}
			}
		})
	}
}

func TestApplyEditsCatalogRoundTrip(t *testing.T) {
	for _, tpl := range Catalog() {
		src := []byte(tpl.YAML)
		same, err := ApplyEdits(src, nil)
		if err != nil || string(same) != tpl.YAML {
			t.Fatalf("%s: no-op changed the file: %v", tpl.ID, err)
		}
		before, issues := Validate(src)
		if len(issues) > 0 {
			t.Fatalf("%s: %v", tpl.ID, issues)
		}
		stage := ""
		if len(before.Stages) > 0 {
			stage = before.Stages[0]
		}
		out, err := ApplyEdits(src, []EditOp{{Op: OpAddJob, Job: "zz-extra", Stage: stage}, {Op: OpRemoveJob, Job: "zz-extra"}})
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		after, _ := Validate(out)
		if !reflect.DeepEqual(before, after) {
			t.Errorf("%s: add then remove changed the pipeline:\n%s", tpl.ID, out)
		}
	}
}
