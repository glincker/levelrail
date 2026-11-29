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

func stagedNames(t *testing.T, dir string) string {
	t.Helper()
	out, err := git(dir, "diff", "--cached", "--name-only")
	if err != nil {
		t.Fatalf("git diff --cached: %v %s", err, out)
	}
	return string(out)
}

func TestStagedFixAddStagesOnlyDeclaredOutputs(t *testing.T) {
	dir := scratchRepo(t)
	t.Chdir(dir)
	write(t, dir, "unrelated.txt", "keep me unstaged\n")
	var out, errb bytes.Buffer
	if code := run([]string{"-staged", "-fix", "-add"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errb.String())
	}
	if b, _ := os.ReadFile("out.txt"); string(b) != "fresh\n" {
		t.Fatalf("out.txt = %q", b)
	}
	staged := stagedNames(t, dir)
	if !strings.Contains(staged, "out.txt") || strings.Contains(staged, "unrelated.txt") {
		t.Fatalf("staged set wrong:\n%s", staged)
	}
	if out, _ := git(dir, "diff", "--name-only"); len(out) != 0 {
		t.Fatalf("regenerated output left unstaged edits:\n%s", out)
	}
}

func TestStagedFixAddWithoutMatchingInputIsNoOp(t *testing.T) {
	dir := scratchRepo(t)
	t.Chdir(dir)
	if out, err := git(dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "base"); err != nil {
		t.Fatalf("commit: %v %s", err, out)
	}
	write(t, dir, "unrelated.txt", "x\n")
	if out, err := git(dir, "add", "unrelated.txt"); err != nil {
		t.Fatalf("add: %v %s", err, out)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"-staged", "-fix", "-add"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "nothing to do") {
		t.Fatalf("expected the no-op path:\n%s", out.String())
	}
	if b, _ := os.ReadFile("out.txt"); string(b) != "stale\n" {
		t.Fatal("a commit touching no input regenerated a file")
	}
}

func TestAddSkipsOutputWithUnstagedEdits(t *testing.T) {
	dir := scratchRepo(t)
	t.Chdir(dir)
	if out, err := git(dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "base"); err != nil {
		t.Fatalf("commit: %v %s", err, out)
	}
	write(t, dir, "out.txt", "hand edit\n")
	write(t, dir, "in.txt", "newer\n")
	if out, err := git(dir, "add", "in.txt"); err != nil {
		t.Fatalf("add: %v %s", err, out)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"-staged", "-fix", "-add"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	if strings.Contains(stagedNames(t, dir), "out.txt") || !strings.Contains(out.String(), "has unstaged edits") {
		t.Fatalf("an output with unstaged edits was staged:\n%s", out.String())
	}
}

func TestTriggeredFollowsInputsAndOutputs(t *testing.T) {
	dir := scratchRepo(t)
	t.Chdir(dir)
	for path, want := range map[string]int{"in.txt": 0, "out.txt": 0, "README.md": 1} {
		var out, errb bytes.Buffer
		if code := run([]string{"-triggered", "-paths", path}, &out, &errb); code != want {
			t.Errorf("-triggered %s exit %d, want %d", path, code, want)
		}
	}
}

func TestAddNeedsFix(t *testing.T) {
	dir := scratchRepo(t)
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := run([]string{"-add", "-all"}, &out, &errb); code != 2 {
		t.Fatalf("-add without -fix exit %d, want 2", code)
	}
}

func TestCheckEntryRunsInCheckMode(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("REGEN_CACHE_DIR", t.TempDir())
	write(t, dir, "scripts/regen/manifest.yaml", `entries:
  - id: guard
    kind: check
    run: ["sh", "-c", "test -f ok.txt"]
    inputs: ["in.txt"]
    fix: create ok.txt
`)
	write(t, dir, "in.txt", "x\n")
	if out, err := git(dir, "init", "-q"); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	if out, err := git(dir, "add", "."); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := run([]string{"-check", "-all"}, &out, &errb); code != 1 || !strings.Contains(out.String(), "failed: guard fix: create ok.txt") {
		t.Fatalf("failing guard exit %d:\n%s", code, out.String())
	}
	write(t, dir, "ok.txt", "")
	out.Reset()
	if code := run([]string{"-check", "-all"}, &out, &errb); code != 0 {
		t.Fatalf("passing guard exit %d:\n%s", code, out.String())
	}
	out.Reset()
	if code := run([]string{"-check", "-all", "-generators-only"}, &out, &errb); code != 0 || strings.Contains(out.String(), "guard") {
		t.Fatalf("-generators-only ran a guard:\n%s", out.String())
	}
}

const resolveManifest = `entries:
  - id: joined
    kind: generator
    run: ["sh", "-c", "tr '\\n' ' ' < in.txt > out.txt; echo >> out.txt"]
    inputs: ["in.txt"]
    outputs: ["out.txt"]
    deterministic: content
`

func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "commit.gpgsign=false", "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)
	if out, err := git(dir, full...); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// conflictRepo has two branches that regenerate the same out.txt line, plus a hand written notes.txt both edit.
func conflictRepo(t *testing.T, inputConflict bool) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("REGEN_CACHE_DIR", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	write(t, dir, "scripts/regen/manifest.yaml", resolveManifest)
	write(t, dir, "in.txt", "a\nb\nc\n")
	write(t, dir, "out.txt", "a b c \n")
	write(t, dir, "notes.txt", "base\n")
	if out, err := git(dir, "init", "-q", "-b", "main"); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	mustGit(t, dir, "add", ".")
	mustGit(t, dir, "commit", "-qm", "base")
	mustGit(t, dir, "checkout", "-qb", "feat")
	third := "c"
	if inputConflict {
		third = "b"
	}
	write(t, dir, "in.txt", "a\nb\nC\n")
	if inputConflict {
		write(t, dir, "in.txt", "a\nFEAT\nc\n")
	}
	write(t, dir, "out.txt", strings.Replace("a b "+third+" \n", "c", "C", 1))
	write(t, dir, "notes.txt", "feat\n")
	mustGit(t, dir, "commit", "-qam", "feat")
	mustGit(t, dir, "checkout", "-q", "main")
	if inputConflict {
		write(t, dir, "in.txt", "a\nMAIN\nc\n")
		write(t, dir, "out.txt", "a MAIN c \n")
	} else {
		write(t, dir, "in.txt", "A\nb\nc\n")
		write(t, dir, "out.txt", "A b c \n")
	}
	write(t, dir, "notes.txt", "main\n")
	mustGit(t, dir, "commit", "-qam", "main")
	mustGit(t, dir, "checkout", "-q", "feat")
	if out, err := git(dir, "rebase", "main"); err == nil {
		t.Fatalf("rebase should conflict:\n%s", out)
	}
	return dir
}

func TestResolveRegeneratesGeneratedAndLeavesHandwritten(t *testing.T) {
	dir := conflictRepo(t, false)
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := run([]string{"-resolve"}, &out, &errb); code != 1 {
		t.Fatalf("exit %d, want 1 (notes.txt still conflicted)\n%s%s", code, out.String(), errb.String())
	}
	if b, _ := os.ReadFile("out.txt"); string(b) != "A b C \n" {
		t.Fatalf("out.txt = %q, want regenerated from merged inputs", b)
	}
	if b, _ := os.ReadFile("notes.txt"); !strings.Contains(string(b), "<<<<<<<") {
		t.Fatalf("hand written notes.txt was touched: %q", b)
	}
	left, _ := git(dir, "diff", "--name-only", "--diff-filter=U")
	if strings.TrimSpace(string(left)) != "notes.txt" {
		t.Fatalf("unmerged paths = %q, want only notes.txt", left)
	}
	if !strings.Contains(out.String(), "resolved: out.txt") || !strings.Contains(out.String(), "left alone (not a generated output): notes.txt") {
		t.Fatalf("report missing lines:\n%s", out.String())
	}
}

func TestResolveRefusesWhenInputUnresolved(t *testing.T) {
	dir := conflictRepo(t, true)
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := run([]string{"-resolve"}, &out, &errb); code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "refusing") || !strings.Contains(out.String(), "in.txt (input of joined)") {
		t.Fatalf("no refusal naming the input:\n%s", out.String())
	}
	if b, _ := os.ReadFile("out.txt"); !strings.Contains(string(b), "<<<<<<<") {
		t.Fatalf("out.txt must keep its markers on refusal: %q", b)
	}
}

func TestExplainBudgetNamesFileAndLine(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "scripts/regen/manifest.yaml", scratchManifest)
	write(t, dir, "scripts/check-fanin.sh", "echo 'fan-in over budget: internal/x has 30 dependents (budget 25)'\necho 'top fan-in:'\necho '30 internal/x'\nexit 1\n")
	write(t, dir, "scripts/check-perf-budget.sh", "echo 'perf budget exceeded: idle_rss_mb is 260 (budget 238)'\nexit 1\n")
	if out, err := git(dir, "init", "-q"); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := run([]string{"-explain-budget"}, &out, &errb); code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, out.String())
	}
	for _, want := range []string{"internal/x 30", "scripts/fanin-budget.txt", "30 internal/x", "idle_rss_mb 260", "scripts/perf-budget.txt", "owner approval"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("explain output lacks %q:\n%s", want, out.String())
		}
	}
}
