package pipeline

import (
	"fmt"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const releaseYAML = `
version: 1
on:
  manual:
    inputs:
      version: { type: string }
jobs:
  t:
    steps:
      - uses: release
        id: rel
        with: { tag: "v${{ inputs.version }}", prerelease: "true" }
`

func TestReleaseStep(t *testing.T) {
	t.Parallel()
	def, issues := Validate([]byte(releaseYAML))
	if len(issues) > 0 {
		t.Fatalf("issues = %v", issues)
	}
	if p := PrivilegedSteps(def, "web"); strings.Join(p.ReleaseApps, ",") != "web" || p.Empty() {
		t.Fatalf("a release step is not privileged: %+v", p)
	}
	for version, ok := range map[string]bool{"1.2.3": true, "1..2": false, "1 --x": false} {
		h := newHarness(t, okHandler)
		ops := &fakeOps{}
		h.e.cfg.Ops = ops
		run := h.start(h.save(releaseYAML), StartOptions{SHA: strings.Repeat("a", 40), Inputs: map[string]string{"version": version}})
		got := h.done(run.ID)
		if (got.Status == store.PipelineStatusSucceeded) != ok || (len(ops.releases) == 1) != ok {
			t.Fatalf("version %q: run = %s (%s), releases = %+v\n%s", version, got.Status, got.Reason, ops.releases, h.dump(run.ID))
		}
		if ok && (ops.releases[0].Tag != "v"+version || ops.releases[0].App != run.AppName || !ops.releases[0].Prerelease) {
			t.Fatalf("release = %+v", ops.releases[0])
		}
	}
	for with, want := range map[string]string{
		"{ app: other }":        "does not take with.app",
		"{ tag: 'a b' }":        "not a valid tag name",
		"{ draft: 'true' }":     "",
		"{ draft: 'false' }":    "only creates a draft",
		"{ draft: maybe }":      "only creates a draft",
		"{ publish: 'true' }":   "only creates a draft",
		"{ prerelease: maybe }": "must be true or false",
	} {
		_, issues := Validate([]byte("version: 1\njobs:\n  t:\n    steps:\n      - uses: release\n        with: " + with + "\n"))
		if (len(issues) == 0) != (want == "") || !strings.Contains(fmt.Sprint(issues), want) {
			t.Errorf("with %s: issues = %v, want %q", with, issues, want)
		}
	}
}
