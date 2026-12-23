package pipeline

import (
	"context"
	"errors"
	"github.com/glincker/levelrail/internal/docker"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const retryYAML = "version: 1\njobs:\n" +
	"  a:\n    image: x\n    steps:\n      - run: step-a\n" +
	"  b:\n    image: x\n    needs: [a]\n    steps:\n      - run: step-b\n" +
	"  c:\n    image: x\n    needs: [b]\n    steps:\n      - run: step-c\n" +
	"  d:\n    image: x\n    steps:\n      - run: step-d\n"

func TestRetryJobRerunsOnlyJobAndDependents(t *testing.T) {
	t.Parallel()
	var bCalls atomic.Int32
	h := newHarness(t, func(s string) execResult {
		if strings.Contains(s, "step-b") && bCalls.Add(1) == 1 {
			return execResult{Exit: 1}
		}
		return execResult{Output: "ok\n"}
	})
	run := h.start(h.save(retryYAML), StartOptions{})
	if got := h.done(run.ID); got.Status != store.PipelineStatusFailed {
		t.Fatalf("first run = %s\n%s", got.Status, h.dump(run.ID))
	}
	if _, err := h.e.RetryJob(context.Background(), run.ID, "a"); !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("retry of a succeeded job = %v, want ErrNotRetryable", err)
	}
	if _, err := h.e.RetryJob(context.Background(), run.ID, "nope"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("retry of unknown job = %v", err)
	}
	keys, err := h.e.RetryJob(context.Background(), run.ID, "b")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sortedCopy(keys), ","); got != "b,c" {
		t.Fatalf("retried jobs = %s, want b,c", got)
	}
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded || got.FinishedAt == nil {
		t.Fatalf("run after retry = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
	if n := h.rt.ran("step-a"); n != 1 {
		t.Errorf("upstream a ran %d times, want 1", n)
	}
	if n := h.rt.ran("step-d"); n != 1 {
		t.Errorf("sibling d ran %d times, want 1", n)
	}
	if n := h.rt.ran("step-b"); n != 2 {
		t.Errorf("b ran %d times, want 2", n)
	}
	if n := h.rt.ran("step-c"); n != 1 {
		t.Errorf("c ran %d times, want 1 (skipped the first time)", n)
	}
}

func TestRerunFailedAndActiveRunRefused(t *testing.T) {
	t.Parallel()
	var bCalls atomic.Int32
	h := newHarness(t, func(s string) execResult {
		if strings.Contains(s, "step-b") && bCalls.Add(1) == 1 {
			return execResult{Exit: 1}
		}
		return execResult{Output: "ok\n"}
	})
	run := h.start(h.save(retryYAML), StartOptions{})
	if _, err := h.e.RerunFailed(context.Background(), run.ID); !errors.Is(err, ErrRunActive) {
		t.Fatalf("rerun of an active run = %v, want ErrRunActive", err)
	}
	h.done(run.ID)
	if _, err := h.e.RerunFailed(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
	if n := h.rt.ran("step-a"); n != 1 {
		t.Errorf("a ran %d times, want 1", n)
	}
	if _, err := h.e.RerunFailed(context.Background(), run.ID); !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("rerun of a clean run = %v, want ErrNotRetryable", err)
	}
}

func TestCancelJobLeavesSiblingsRunning(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(s string) execResult {
		if strings.Contains(s, "step-b") {
			return execResult{Block: true}
		}
		return execResult{Output: "ok\n"}
	})
	run := h.start(h.save(retryYAML), StartOptions{})
	h.until(run.ID, func(store.PipelineRun) bool { return h.jobs(run.ID)["b"].Status == store.PipelineStatusRunning })
	if err := h.e.CancelJob(context.Background(), run.ID, "b"); err != nil {
		t.Fatal(err)
	}
	got := h.done(run.ID)
	jobs := h.jobs(run.ID)
	if jobs["b"].Status != store.PipelineStatusCancelled || jobs["c"].Status != store.PipelineStatusCancelled {
		t.Fatalf("b and c should be cancelled: %s", h.dump(run.ID))
	}
	if jobs["d"].Status != store.PipelineStatusSucceeded || jobs["a"].Status != store.PipelineStatusSucceeded {
		t.Fatalf("a and d should have finished: %s", h.dump(run.ID))
	}
	if jobs["b"].Reason != "job cancelled" || got.Status != store.PipelineStatusCancelled {
		t.Fatalf("reason %q run %s", jobs["b"].Reason, got.Status)
	}
	if err := h.e.CancelJob(context.Background(), run.ID, "b"); !errors.Is(err, ErrRunFinished) {
		t.Fatalf("cancel after finish = %v", err)
	}
}

func TestRetryRefusedForRejectedHold(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	run := h.start(h.save(retryYAML), StartOptions{Hold: "fork"})
	if _, err := h.db.DecidePipelineRunHold(context.Background(), run.ID, false, "me", h.e.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	h.done(run.ID)
	if _, err := h.e.RerunFailed(context.Background(), run.ID); !errors.Is(err, ErrRunHeld) {
		t.Fatalf("retry of a rejected run = %v, want ErrRunHeld", err)
	}
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func TestRetryAfterRunEndKeepsArtifactVolume(t *testing.T) {
	t.Parallel()
	var downloads atomic.Int32
	h := newHarnessWithArtifacts(t, func(s string) execResult {
		if strings.Contains(s, "/artifacts/out/.") && downloads.Add(1) == 1 {
			return execResult{Exit: 1}
		}
		return execResult{Output: "ok\n"}
	}, newArtifactStoreT(t, ArtifactLimits{Retention: time.Hour}))
	rt := &orphanRuntime{fakeRuntime: h.rt}
	h.e.cfg.InstanceID = "me"
	h.e.cfg.Runtime = func(string) (Runtime, error) { return rt, nil }
	run := h.start(h.save("version: 1\njobs:\n"+
		"  a:\n    image: x\n    steps:\n      - uses: artifact-upload\n        with: {name: out, path: out}\n"+
		"  b:\n    image: x\n    needs: [a]\n    steps:\n      - uses: artifact-download\n        with: {name: out}\n"), StartOptions{})
	if got := h.done(run.ID); got.Status != store.PipelineStatusFailed {
		t.Fatalf("first run = %s\n%s", got.Status, h.dump(run.ID))
	}
	vol := h.e.artifactsVolume(run.ID)
	if slices.Contains(rt.dropped, vol) {
		t.Fatal("artifact volume removed while the failed job can be retried")
	}
	rt.vols = []docker.NamedVolume{{Name: vol}}
	h.e.sweepRetryVolumes(context.Background())
	if slices.Contains(rt.dropped, vol) {
		t.Fatal("sweep removed a volume inside retention")
	}
	if _, err := h.e.RetryJob(context.Background(), run.ID, "b"); err != nil {
		t.Fatal(err)
	}
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("retried run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
	if !slices.Contains(rt.dropped, vol) {
		t.Fatal("artifact volume kept after the run succeeded")
	}
}

type ambiguousRunStore struct{ *store.DB }

func (ambiguousRunStore) GetPipelineRunIDByPrefix(context.Context, string) (string, error) {
	return "", store.ErrPipelineRunPrefixAmbiguous
}

func TestSweepRetryVolumesKeepsVolumeWithAmbiguousPrefix(t *testing.T) {
	t.Parallel()
	h := newHarnessWithArtifacts(t, func(string) execResult { return execResult{} }, newArtifactStoreT(t, ArtifactLimits{Retention: time.Hour}))
	rt := &orphanRuntime{fakeRuntime: h.rt, vols: []docker.NamedVolume{{Name: "t-pl-deadbeef-art"}}}
	h.e.cfg.InstanceID = "me"
	h.e.cfg.Runtime = func(string) (Runtime, error) { return rt, nil }
	h.e.cfg.Store = ambiguousRunStore{h.db}
	h.e.sweepRetryVolumes(context.Background())
	if len(rt.dropped) != 0 {
		t.Fatalf("ambiguous prefix volume removed: %v", rt.dropped)
	}
}
