package pipeline

import (
	"strings"
	"testing"
)

const stageV2Base = `version: 2
stages: [build, test]
jobs:
  compile:
    stage: build
    image: alpine
    steps: [{run: "true"}]
  lint:
    stage: build
    image: alpine
    steps: [{run: "true"}]
  unit:
    stage: test
    image: alpine
    steps: [{run: "true"}]
`

func TestStageGraphV2Accepts(t *testing.T) {
	def, issues := Validate([]byte(stageV2Base))
	if len(issues) > 0 || def == nil {
		t.Fatalf("issues = %v", issues)
	}
	got := implicitNeeds(def, "unit", def.Jobs["unit"])
	if strings.Join(got, ",") != "compile,lint" {
		t.Fatalf("unit needs = %v", got)
	}
	if n := implicitNeeds(def, "lint", def.Jobs["lint"]); len(n) != 0 {
		t.Fatalf("same-stage jobs must run in parallel, got needs %v", n)
	}
}

func TestStageGraphV2Rejects(t *testing.T) {
	tests := []struct{ name, yaml, want string }{
		{"no stages", "version: 2\njobs:\n  a:\n    steps: [{run: \"true\"}]\n", "requires a stages list"},
		{"job without stage", strings.Replace(stageV2Base, "  lint:\n    stage: build", "  lint:\n    stage: \"\"", 1), "has no stage"},
		{"unknown stage", strings.Replace(stageV2Base, "stage: test", "stage: ship", 1), `stage "ship" is not listed`},
		{"empty stage", strings.Replace(stageV2Base, "[build, test]", "[build, test, deploy]", 1), `stage "deploy" has no jobs`},
		{"later stage need", strings.Replace(stageV2Base, "  compile:\n    stage: build", "  compile:\n    stage: build\n    needs: [unit]", 1), "later stage"},
		{"cycle", strings.Replace(stageV2Base, "  lint:\n    stage: build", "  lint:\n    stage: build\n    needs: [compile]", 1) + "  extra:\n    stage: build\n    needs: [extra2]\n    steps: [{run: \"true\"}]\n  extra2:\n    stage: build\n    needs: [extra]\n    steps: [{run: \"true\"}]\n", "dependency cycle"},
	}
	for _, tc := range tests {
		def, issues := Validate([]byte(tc.yaml))
		if def != nil || len(issues) == 0 {
			t.Errorf("%s: accepted", tc.name)
			continue
		}
		var all []string
		for _, i := range issues {
			all = append(all, i.Message)
		}
		if !strings.Contains(strings.Join(all, "|"), tc.want) {
			t.Errorf("%s: issues = %v, want %q", tc.name, all, tc.want)
		}
	}
}

// Version 1 keeps the loose behaviour: stages optional, jobs may skip a stage.
func TestStageGraphV1Unchanged(t *testing.T) {
	v1 := `version: 1
stages: [build, test, unused]
jobs:
  compile:
    stage: build
    image: alpine
    steps: [{run: "true"}]
  free:
    image: alpine
    steps: [{run: "true"}]
`
	def, issues := Validate([]byte(v1))
	if len(issues) > 0 || def == nil {
		t.Fatalf("v1 issues = %v", issues)
	}
	if def.StrictStages() {
		t.Fatal("v1 must not be strict")
	}
	if n := implicitNeeds(def, "free", def.Jobs["free"]); len(n) != 0 {
		t.Fatalf("unstaged job needs = %v", n)
	}
}
