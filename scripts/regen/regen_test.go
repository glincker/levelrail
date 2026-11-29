package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const scratchManifest = `entries:
  - id: demo
    kind: generator
    run: ["sh", "-c", "cp in.txt out.txt"]
    inputs: ["in.txt"]
    outputs: ["out.txt"]
    deterministic: content
`

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:gosec // fixed git verbs in a test
	return cmd.CombinedOutput()
}

// scratchRepo is a throwaway git repo with one generator whose committed output is stale.
func scratchRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("REGEN_CACHE_DIR", t.TempDir())
	write(t, dir, "scripts/regen/manifest.yaml", scratchManifest)
	write(t, dir, "in.txt", "fresh\n")
	write(t, dir, "out.txt", "stale\n")
	if out, err := git(dir, "init", "-q"); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	if out, err := git(dir, "add", "."); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	return dir
}

func TestFixRewritesStaleOutputOnScratchCopy(t *testing.T) {
	dir := scratchRepo(t)
	t.Chdir(dir)

	var out, errb bytes.Buffer
	if code := run([]string{"--check", "--all"}, &out, &errb); code != 1 {
		t.Fatalf("check on stale tree exit %d, want 1\n%s%s", code, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "stale: out.txt (demo) fix: sh -c cp in.txt out.txt") {
		t.Fatalf("check must name the stale file and its fix command:\n%s", out.String())
	}
	if b, _ := os.ReadFile("out.txt"); string(b) != "stale\n" {
		t.Fatal("--check wrote a tracked file")
	}

	out.Reset()
	if code := run([]string{"--fix", "--all"}, &out, &errb); code != 0 {
		t.Fatalf("fix exit %d\n%s%s", code, out.String(), errb.String())
	}
	if b, _ := os.ReadFile("out.txt"); string(b) != "fresh\n" {
		t.Fatalf("out.txt = %q after --fix", b)
	}
	out.Reset()
	if code := run([]string{"--check", "--all", "--timings"}, &out, &errb); code != 0 {
		t.Fatalf("check after fix exit %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "timings:") {
		t.Fatalf("--timings printed no table:\n%s", out.String())
	}
}

func TestPoisonedCacheEntryIsNeverReused(t *testing.T) {
	dir := scratchRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "out.txt"), []byte("fresh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	m, err := loadManifest(filepath.Join(dir, manifestRel))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := repoFiles(ctx, dir)
	r := &Runner{root: dir, m: m, files: files, set: loadSettings(), binDir: t.TempDir()}
	e := m.byID("demo")

	if res := r.check(ctx, e); res.Status != stOK {
		t.Fatalf("first check = %s %s", res.Status, res.Detail)
	}
	if res := r.check(ctx, e); res.Status != stCached {
		t.Fatalf("second check = %s, want cached", res.Status)
	}
	key, err := r.key(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	writeCache("demo", cacheRecord{Key: key, Outputs: "deadbeef"}, 0)
	if res := r.check(ctx, e); res.Status == stCached {
		t.Fatal("cache entry whose output hash does not match was reused")
	}
	// Corrupt the output after a clean run: the cached record must not hide it.
	if err := os.WriteFile(filepath.Join(dir, "out.txt"), []byte("tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := r.check(ctx, e); res.Status != stStale {
		t.Fatalf("tampered output = %s, want stale", res.Status)
	}
}

func TestTrimCacheDropsOldestFirst(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i, name := range []string{"old.json", "mid.json", "new.json"} {
		write(t, dir, name, strings.Repeat("x", 100))
		mod := now.Add(time.Duration(i-3) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, name), mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	trimCache(dir, 250)
	if _, err := os.Stat(filepath.Join(dir, "old.json")); err == nil {
		t.Fatal("oldest record survived the trim")
	}
	for _, keep := range []string{"mid.json", "new.json"} {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("%s was removed: %v", keep, err)
		}
	}
	trimCache(dir, 0)
	if _, err := os.Stat(filepath.Join(dir, "mid.json")); err != nil {
		t.Fatal("max 0 must keep everything")
	}
}

func TestCachedCheckBuildsNothing(t *testing.T) {
	dir := scratchRepo(t)
	m, _ := loadManifest(filepath.Join(dir, manifestRel))
	m.Entries[0].Run = []string{"go:./nonexistent"}
	m.Entries[0].CheckRun = []string{"go:./nonexistent", "--check"}
	ctx := context.Background()
	files, _ := repoFiles(ctx, dir)
	r := &Runner{root: dir, m: m, files: files, set: loadSettings(), binDir: t.TempDir()}
	e := m.byID("demo")
	key, err := r.key(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	writeCache("demo", cacheRecord{Key: key, Outputs: r.outputsHash(e)}, 0)
	if res := r.check(ctx, e); res.Status != stCached {
		t.Fatalf("status %s, want cached without building", res.Status)
	}
	if len(r.bins) != 0 || r.buildTime() != 0 {
		t.Fatal("a cache hit triggered a build")
	}
}
