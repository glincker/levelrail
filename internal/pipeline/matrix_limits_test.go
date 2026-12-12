package pipeline

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestMatrixFailFastSkipsUnstartedInstances(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(s string) execResult {
		if strings.Contains(s, "go 1.21") {
			return execResult{Output: "boom\n", Exit: 1}
		}
		return execResult{Output: "ok\n"}
	})
	run := h.start(h.save(`
version: 1
jobs:
  test:
    image: a
    matrix: { go: ["1.21", "1.22", "1.23"], fail_fast: true, max_parallel: 1 }
    steps:
      - run: echo go ${{ matrix.go }}
`), StartOptions{})
	got := h.done(run.ID)
	if got.Status != store.PipelineStatusFailed {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
	jobs := h.jobs(run.ID)
	if jobs["test[go=1.21]"].Status != store.PipelineStatusFailed {
		t.Fatalf("first instance: %s", h.dump(run.ID))
	}
	for _, k := range []string{"test[go=1.22]", "test[go=1.23]"} {
		if jobs[k].Status != store.PipelineStatusSkipped || !strings.Contains(jobs[k].Reason, "fail_fast") {
			t.Fatalf("%s should be skipped by fail_fast: %s", k, h.dump(run.ID))
		}
	}
	if h.rt.ran("echo go 1.22") != 0 {
		t.Error("a skipped instance ran")
	}
}

func TestMatrixMaxParallelRunsEveryInstance(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	run := h.start(h.save(`
version: 1
jobs:
  test:
    image: a
    matrix: { go: ["1.22", "1.23", "1.24"], max_parallel: 1 }
    steps:
      - run: echo go ${{ matrix.go }}
`), StartOptions{})
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
	for _, v := range []string{"1.22", "1.23", "1.24"} {
		if h.rt.ran("echo go "+v) != 1 {
			t.Errorf("instance %s did not run once", v)
		}
	}
}

func TestMatrixMaxParallelValidation(t *testing.T) {
	t.Parallel()
	_, issues := Validate([]byte("version: 1\njobs:\n  t:\n    image: a\n    matrix: { go: [\"1\"], max_parallel: -1 }\n    steps:\n      - run: x\n"))
	found := false
	for _, is := range issues {
		found = found || strings.HasSuffix(is.Path, "matrix.max_parallel")
	}
	if !found {
		t.Fatalf("negative max_parallel not rejected: %+v", issues)
	}
}
