package pipeline

import (
	"slices"
	"strings"
	"testing"
)

const localFixture = `version: 1
name: ci
jobs:
  ship:
    image: alpine
    needs: [test]
    steps:
      - uses: deploy
        with: {service: web, image: x}
  test:
    image: alpine
    needs: [lint]
    services:
      - {name: db, image: redis}
    steps:
      - run: echo ${{ secrets.TOKEN }}
  lint:
    image: alpine
    steps:
      - run: "true"
`

func TestPlanLocal(t *testing.T) {
	p, issues := PlanLocal([]byte(localFixture), "test")
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	if !slices.Equal(p.Jobs, []string{"lint", "test"}) || strings.Contains(p.YAML, "ship") {
		t.Fatalf("jobs %v yaml %s", p.Jobs, p.YAML)
	}
	if len(p.Unsupported) != 0 || !slices.Equal(p.Secrets, []string{"TOKEN"}) {
		t.Fatalf("unsupported %v secrets %v", p.Unsupported, p.Secrets)
	}
	all, issues := PlanLocal([]byte(localFixture), "")
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	if len(all.Unsupported) != 1 || all.Unsupported[0].Path != "jobs.ship.steps.0.uses" {
		t.Fatalf("unsupported %v", all.Unsupported)
	}
	if _, issues := PlanLocal([]byte(localFixture), "nope"); len(issues) == 0 {
		t.Fatal("unknown job accepted")
	}
}
