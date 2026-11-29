package pipeline

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func baseKeyInput() stepKeyInput {
	return stepKeyInput{App: "web", Image: "node:22", Kind: KindRun, Script: "npm ci", Paths: []string{"node_modules"}, EnvNames: []string{"B", "A"}, FilesHash: "f1"}
}

func TestStepCacheKeyStability(t *testing.T) {
	t.Parallel()
	base := stepCacheKey(baseKeyInput())
	same := baseKeyInput()
	same.EnvNames = []string{"A", "B", "A"}
	if stepCacheKey(same) != base {
		t.Fatal("env name order or duplicates changed the key")
	}
	mut := map[string]func(*stepKeyInput){
		"app":      func(i *stepKeyInput) { i.App = "api" },
		"image":    func(i *stepKeyInput) { i.Image = "node:24" },
		"script":   func(i *stepKeyInput) { i.Script = "npm install" },
		"files":    func(i *stepKeyInput) { i.FilesHash = "f2" },
		"envname":  func(i *stepKeyInput) { i.EnvNames = append(i.EnvNames, "C") },
		"path":     func(i *stepKeyInput) { i.Paths = []string{"dist"} },
		"upstream": func(i *stepKeyInput) { i.Upstream = []string{"u"} },
		"literal":  func(i *stepKeyInput) { i.Literal = "x" },
		"with":     func(i *stepKeyInput) { i.With = map[string]string{"command": "go test"} },
	}
	for name, f := range mut {
		in := baseKeyInput()
		f(&in)
		if stepCacheKey(in) == base {
			t.Errorf("changing %s did not change the key", name)
		}
	}
}

func TestStepCacheWritablePolicy(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		run  store.PipelineRun
		want bool
	}{
		"manual":       {store.PipelineRun{TriggerKind: TriggerManual}, true},
		"push":         {store.PipelineRun{TriggerKind: TriggerPush}, true},
		"pull request": {store.PipelineRun{TriggerKind: TriggerPullRequest}, false},
		"held":         {store.PipelineRun{TriggerKind: TriggerManual, HoldState: store.HoldApproved}, false},
	}
	for name, c := range cases {
		if got := stepCacheWritable(c.run); got != c.want {
			t.Errorf("%s: writable = %v, want %v", name, got, c.want)
		}
	}
}

func saveEntry(t *testing.T, c *DiskStepCache, app, fam, key string, size int) {
	t.Helper()
	_, err := c.Save(app, fam, key, 0, func(w io.Writer) error { _, err := w.Write(bytes.Repeat([]byte("x"), size)); return err })
	if err != nil {
		t.Fatal(err)
	}
}

func TestDiskStepCache(t *testing.T) {
	t.Parallel()
	c, err := NewDiskStepCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saveEntry(t, c, "web", "deps", "k1", 10)
	if hit, ok, _ := c.Find("web", "deps", "k1", nil, time.Hour); !ok || !hit.Exact {
		t.Fatalf("exact lookup = %+v %v", hit, ok)
	}
	if _, ok, _ := c.Find("api", "deps", "k1", nil, time.Hour); ok {
		t.Fatal("another app read this app's entry")
	}
	hit, ok, _ := c.Find("web", "deps", "k2", []string{"deps"}, time.Hour)
	if !ok || hit.Exact || hit.Entry.Key != "k1" {
		t.Fatalf("restore key lookup = %+v %v", hit, ok)
	}
	if _, ok, _ := c.Find("web", "deps", "k2", nil, time.Hour); ok {
		t.Fatal("miss expected without restore keys")
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(c.entryPath("web", "deps", "k1"), old, old); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := c.Find("web", "deps", "k1", nil, time.Hour); ok {
		t.Fatal("expired entry was served")
	}
}

func TestDiskStepCacheBounds(t *testing.T) {
	t.Parallel()
	c, _ := NewDiskStepCache(t.TempDir())
	_, err := c.Save("web", "f", "big", 5, func(w io.Writer) error { _, err := w.Write([]byte("0123456789")); return err })
	if !errors.Is(err, ErrStepCacheTooLarge) {
		t.Fatalf("oversized save err = %v", err)
	}
	if es, _ := c.List("web"); len(es) != 0 {
		t.Fatalf("partial entry left behind: %v", es)
	}
	saveEntry(t, c, "web", "f", "old", 10)
	past := time.Now().Add(-time.Minute)
	_ = os.Chtimes(c.entryPath("web", "f", "old"), past, past)
	saveEntry(t, c, "api", "f", "new", 10)
	if err := c.Prune(15, 0); err != nil {
		t.Fatal(err)
	}
	if es, _ := c.List("web"); len(es) != 0 {
		t.Fatal("oldest entry survived the size bound")
	}
	if es, _ := c.List("api"); len(es) != 1 {
		t.Fatal("newest entry was evicted")
	}
	n, freed, err := c.Clear("api")
	if err != nil || n != 1 || freed != 10 {
		t.Fatalf("clear = %d %d %v", n, freed, err)
	}
}

func TestJobCacheTally(t *testing.T) {
	t.Parallel()
	var none jobCacheTally
	if _, ok := none.result(); ok {
		t.Fatal("no cached steps must stay unknown")
	}
	var all jobCacheTally
	all.record("a", "s1", cacheHit, "")
	if c, _ := all.result(); c.State != cacheHit {
		t.Fatalf("state = %s", c.State)
	}
	var mixed jobCacheTally
	mixed.record("a", "s1", cacheHit, "")
	mixed.record("b", "s2", cacheMiss, "no entry for these inputs")
	if c, _ := mixed.result(); c.State != cachePartial || c.MissStep != "s2" || c.Cached != 1 || c.Vertices != 2 {
		t.Fatalf("mixed = %+v", c)
	}
	var miss jobCacheTally
	miss.record("a", "s1", cacheMiss, "x")
	if c, _ := miss.result(); c.State != cacheMiss {
		t.Fatalf("state = %s", c.State)
	}
}

const stepCacheFlow = `
version: 1
on:
  manual:
  pull_request:
jobs:
  build:
    image: alpine
    steps:
      - run: make deps %s
        cache:
          paths: [deps]
          key: deps
`

func cacheHarness(t *testing.T) (*harness, *DiskStepCache) {
	t.Helper()
	c, err := NewDiskStepCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, db: openStore(t), rt: newFakeRuntime(func(string) execResult { return execResult{Output: "ok\n"} }), act: &fakeActions{}, stepCache: c}
	h.e = h.newEngine()
	t.Cleanup(func() { h.e.Close() })
	tarBytes := dockerTar(t, []tarEntry{{name: "deps/", typ: tar.TypeDir}, {name: "deps/lib", body: "data"}})
	h.rt.copyOut = func(context.Context, string, string, int64) (io.ReadCloser, docker.PathStat, error) {
		return io.NopCloser(bytes.NewReader(tarBytes)), docker.PathStat{Name: "deps", Mode: os.ModeDir | 0o755}, nil
	}
	return h, c
}

func runCacheFlow(t *testing.T, h *harness, variant, trigger string) store.PipelineJob {
	t.Helper()
	run := h.start(h.save(strings.Replace(stepCacheFlow, "%s", variant, 1)), StartOptions{Trigger: trigger})
	got := h.done(run.ID)
	if got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s %q\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
	return h.jobs(run.ID)["build"]
}

func TestStepCacheHitSkipsStepAndRecordsState(t *testing.T) {
	t.Parallel()
	h, c := cacheHarness(t)
	job := runCacheFlow(t, h, "a", TriggerManual)
	if !strings.Contains(job.CacheJSON, `"state":"miss"`) {
		t.Fatalf("first run cache = %q", job.CacheJSON)
	}
	if es, _ := c.List("web"); len(es) != 1 {
		t.Fatalf("entries after a trusted success = %d", len(es))
	}
	ran := h.rt.ran("make deps a")
	job = runCacheFlow(t, h, "a", TriggerManual)
	if !strings.Contains(job.CacheJSON, `"state":"hit"`) {
		t.Fatalf("second run cache = %q", job.CacheJSON)
	}
	if h.rt.ran("make deps a") != ran {
		t.Error("step ran again on an exact hit")
	}
}

func TestStepCacheUntrustedRunsOnlyRead(t *testing.T) {
	t.Parallel()
	h, c := cacheHarness(t)
	runCacheFlow(t, h, "a", TriggerManual)
	job := runCacheFlow(t, h, "a", TriggerPullRequest)
	if !strings.Contains(job.CacheJSON, `"state":"hit"`) {
		t.Fatalf("untrusted run could not read: %q", job.CacheJSON)
	}
	job = runCacheFlow(t, h, "b", TriggerPullRequest)
	if !strings.Contains(job.CacheJSON, "untrusted run") {
		t.Fatalf("untrusted miss cause = %q", job.CacheJSON)
	}
	if es, _ := c.List("web"); len(es) != 1 {
		t.Fatalf("untrusted run wrote an entry: %d entries", len(es))
	}
}

type failingStepCache struct{ StepCache }

func (failingStepCache) Find(string, string, string, []string, time.Duration) (StepCacheHit, bool, error) {
	return StepCacheHit{}, false, errors.New("backend down")
}

func TestStepCacheFailsOpen(t *testing.T) {
	t.Parallel()
	h, c := cacheHarness(t)
	h.stepCache = failingStepCache{c}
	h.e.Close()
	h.e = h.newEngine()
	t.Cleanup(func() { h.e.Close() })
	job := runCacheFlow(t, h, "a", TriggerManual)
	if !strings.Contains(job.CacheJSON, "cache unavailable") {
		t.Fatalf("cache = %q", job.CacheJSON)
	}
}

func TestStepCacheValidation(t *testing.T) {
	t.Parallel()
	ok := "version: 1\njobs:\n  b:\n    image: alpine\n    steps:\n      - run: x\n        cache:\n          paths: [deps]\n"
	if _, issues := Validate([]byte(ok)); len(issues) != 0 {
		t.Fatalf("valid cache rejected: %v", issues)
	}
	bad := strings.Replace(ok, "[deps]", "[../etc]", 1)
	if _, issues := Validate([]byte(bad)); len(issues) == 0 {
		t.Fatal("path outside the workspace accepted")
	}
}
