package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScopedPipelineNotifyChannelRunsAfterFailure(t *testing.T) {
	t.Parallel()
	owner := store.InstancePipelineOwner()
	h := newHarness(t, func(string) execResult { return execResult{Exit: 1} })
	yaml := "version: 1\njobs:\n  t:\n    image: a\n    steps:\n      - run: \"false\"\n      - uses: notify\n        with:\n          channel: ops\n          on: failure\n          message: nightly failed\n"
	def, issues := Validate([]byte(yaml))
	if len(issues) > 0 || len(ScopedIssues(def, store.PipelineScopeProject)) > 0 {
		t.Fatalf("issues = %v %v", issues, ScopedIssues(def, store.PipelineScopeProject))
	}
	now := time.Now().UTC()
	p, err := h.db.SavePipeline(context.Background(), store.Pipeline{ID: "pipe-n", AppName: owner, Name: "n", YAML: yaml, Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	h.done(h.start(p, StartOptions{}).ID)
	want := owner + "|ops|false|nightly failed"
	if len(h.act.notifies) != 1 || h.act.notifies[0] != want {
		t.Fatalf("notifies = %v, want %q", h.act.notifies, want)
	}
}

func TestScopedIssuesRefuseNotifyWithoutChannel(t *testing.T) {
	t.Parallel()
	def, issues := Validate([]byte("version: 1\njobs:\n  t:\n    steps:\n      - uses: notify\n        with:\n          message: hi\n"))
	if len(issues) > 0 || len(ScopedIssues(def, store.PipelineScopeProject)) != 1 {
		t.Fatalf("issues = %v %v", issues, ScopedIssues(def, store.PipelineScopeProject))
	}
}
