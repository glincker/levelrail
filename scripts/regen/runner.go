package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Result statuses.
const (
	stOK         = "ok"
	stCached     = "cached"
	stStale      = "stale"
	stFixed      = "fixed"
	stFailed     = "failed"
	stUnverified = "unverified"
)

// Result is the outcome of checking or fixing one entry.
type Result struct {
	ID     string
	Status string
	Detail string
	Stale  []string
	Dur    time.Duration
}

// Runner executes manifest entries against one repo checkout.
type Runner struct {
	root   string
	m      *Manifest
	files  []string
	set    Settings
	binDir string
	out    io.Writer

	mu       sync.Mutex
	bins     map[string]string
	buildDur time.Duration
	chain    string
	chainSet bool
}

// argv resolves a "go:<pkg>" head to a built binary, compiling it on first use only.
func (r *Runner) argv(ctx context.Context, in []string) ([]string, error) {
	out := append([]string(nil), in...)
	if len(out) > 0 && strings.HasPrefix(out[0], "go:") {
		bin, err := r.ensureBin(ctx, strings.TrimPrefix(out[0], "go:"))
		if err != nil {
			return nil, err
		}
		out[0] = bin
	}
	return out, nil
}

// ensureBin builds one generator package the first time something needs to run it.
func (r *Runner) ensureBin(ctx context.Context, pkg string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if bin, ok := r.bins[pkg]; ok {
		return bin, nil
	}
	if r.bins == nil {
		r.bins = map[string]string{}
	}
	bin := filepath.Join(r.binDir, filepath.Base(pkg))
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	start := time.Now()
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", bin, pkg) //nolint:gosec // package comes from the checked-in manifest
	cmd.Dir = r.root
	out, err := cmd.CombinedOutput()
	r.buildDur += time.Since(start)
	if err != nil {
		return "", fmt.Errorf("build %s: %w\n%s", pkg, err, out)
	}
	r.bins[pkg] = bin
	return bin, nil
}

func (r *Runner) buildTime() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buildDur
}

// toolchain fingerprints what compiles every Go generator, so a cache hit needs no build.
func (r *Runner) toolchain(ctx context.Context) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.chainSet {
		v, _ := r.exec(ctx, r.root, []string{"go", "version"})
		mod, _ := hashFiles(r.root, []string{"go.mod", "go.sum"})
		r.chain, r.chainSet = strings.TrimSpace(v)+" "+mod, true
	}
	return r.chain
}

func (r *Runner) exec(ctx context.Context, dir string, argv []string) (string, error) {
	if len(argv) == 0 {
		return "", fmt.Errorf("empty command")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv comes from the checked-in manifest
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return buf.String(), err
}

func (r *Runner) missingTool(e *Entry) string {
	for _, n := range e.Needs {
		if p, ok := strings.CutPrefix(n, "path:"); ok {
			if _, err := os.Stat(filepath.Join(r.root, p)); err != nil {
				return p
			}
		} else if _, err := exec.LookPath(n); err != nil {
			return n
		}
	}
	return ""
}

func (r *Runner) key(ctx context.Context, e *Entry) (string, error) {
	in, err := hashFiles(r.root, newGlobSet(e.Inputs).filter(r.files))
	if err != nil {
		return "", err
	}
	parts := []string{e.ID, in, strings.Join(e.Run, " "), strings.Join(e.CheckRun, " ")}
	for _, a := range [][]string{e.CheckRun, e.OverlayRun, e.Run} {
		if len(a) > 0 && strings.HasPrefix(a[0], "go:") {
			parts = append(parts, r.toolchain(ctx))
			break
		}
	}
	parts = append(parts, strings.Join(e.OverlayRun, " "))
	for _, n := range e.Needs {
		if n == "node" {
			v, _ := r.exec(ctx, r.root, []string{"node", "--version"})
			parts = append(parts, strings.TrimSpace(v))
		}
	}
	return cacheKey(parts...), nil
}

// runGuard runs a kind: check entry as-is. It is never cached, its inputs are only a trigger.
func (r *Runner) runGuard(ctx context.Context, e *Entry, res Result, _ time.Time) Result {
	if m := r.missingTool(e); m != "" {
		res.Status, res.Detail = stUnverified, "missing "+m+", CI will verify"
		return res
	}
	argv, err := r.argv(ctx, e.Run)
	if err != nil {
		res.Status, res.Detail = stFailed, firstLines(err.Error(), 6)
		return res
	}
	if out, err := r.exec(ctx, r.root, argv); err != nil {
		res.Status, res.Detail = stFailed, firstLines(out, 6)
		return res
	}
	res.Status = stOK
	return res
}

func (r *Runner) outputsHash(e *Entry) string {
	h, _ := hashFiles(r.root, newGlobSet(e.Outputs).filter(r.files))
	return h
}

// check reports whether the entry's committed outputs match a fresh generation, without writing tracked files.
func (r *Runner) check(ctx context.Context, e *Entry) (res Result) {
	start := time.Now()
	res.ID = e.ID
	defer func() { res.Dur = time.Since(start) }()
	if e.Kind == kindCheck && len(e.Run) > 0 && !e.Unchecked {
		return r.runGuard(ctx, e, res, start)
	}
	if e.Kind == kindCheck || e.Unchecked || (len(e.Run) == 0 && len(e.CheckRun) == 0) {
		res.Status, res.Detail = stUnverified, firstNonEmpty(e.Note, "not run by regen")
		return res
	}
	if m := r.missingTool(e); m != "" {
		res.Status, res.Detail = stUnverified, "missing "+m+", CI will verify"
		return res
	}
	key, err := r.key(ctx, e)
	if err != nil {
		res.Status, res.Detail = stFailed, err.Error()
		return res
	}
	outHash := r.outputsHash(e)
	if r.set.CacheOn {
		if rec, ok := readCache(e.ID); ok && rec.Key == key && rec.Outputs == outHash {
			res.Status = stCached
			return res
		}
	}
	if len(e.CheckRun) > 0 {
		argv, err := r.argv(ctx, e.CheckRun)
		if err != nil {
			res.Status, res.Detail = stFailed, firstLines(err.Error(), 6)
			return res
		}
		out, err := r.exec(ctx, r.root, argv)
		if err != nil {
			if ctx.Err() != nil {
				res.Status, res.Detail = stFailed, ctx.Err().Error()
				return res
			}
			res.Status, res.Detail = stStale, firstLines(out, 3)
			res.Stale = newGlobSet(e.Outputs).filter(r.files)
			return res
		}
	} else {
		stale, out, err := r.overlayCheck(ctx, e)
		if err != nil {
			res.Status, res.Detail = stFailed, err.Error()+"\n"+firstLines(out, 6)
			return res
		}
		if len(stale) > 0 {
			res.Status, res.Stale = stStale, stale
			return res
		}
	}
	res.Status = stOK
	if r.set.CacheOn {
		writeCache(e.ID, cacheRecord{Key: key, Outputs: outHash}, r.set.cacheMaxBytes())
	}
	return res
}

// overlayGenerate runs the generator in a scratch tree of symlinked inputs and copied outputs and returns the files it produced.
func (r *Runner) overlayGenerate(ctx context.Context, e *Entry) (fresh map[string][]byte, out string, err error) {
	tmp, err := os.MkdirTemp("", "regen-"+e.ID+"-")
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	outs := newGlobSet(e.Outputs)
	for _, f := range newGlobSet(e.Inputs).filter(r.files) {
		if outs.match(f) {
			continue
		}
		if err := placeFile(r.root, tmp, f, strings.HasSuffix(f, ".mjs") || strings.HasSuffix(f, ".js")); err != nil {
			return nil, "", err
		}
	}
	if !e.FreshOutputs {
		for _, f := range outs.filter(r.files) {
			if err := placeFile(r.root, tmp, f, true); err != nil {
				return nil, "", err
			}
		}
	}
	for _, g := range e.Outputs {
		if d := staticDir(g); d != "" {
			_ = os.MkdirAll(filepath.Join(tmp, d), 0o750)
		}
	}
	argv := e.OverlayRun
	if len(argv) == 0 {
		argv = e.Run
	}
	full, err := r.argv(ctx, argv)
	if err != nil {
		return nil, "", err
	}
	out, err = r.exec(ctx, tmp, full)
	if err != nil {
		return nil, out, fmt.Errorf("generator failed in scratch tree: %w", err)
	}
	fresh = map[string][]byte{}
	_ = filepath.WalkDir(tmp, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(tmp, p)
		rel = filepath.ToSlash(rel)
		if outs.match(rel) {
			if b, rerr := os.ReadFile(p); rerr == nil { //nolint:gosec // scratch file
				fresh[rel] = b
			}
		}
		return nil
	})
	return fresh, out, nil
}

// overlayCheck lists the outputs whose fresh content differs from the committed file.
func (r *Runner) overlayCheck(ctx context.Context, e *Entry) (stale []string, out string, err error) {
	fresh, out, err := r.overlayGenerate(ctx, e)
	if err != nil {
		return nil, out, err
	}
	seen := map[string]bool{}
	for _, f := range newGlobSet(e.Outputs).filter(r.files) {
		seen[f] = true
		cur, rerr := os.ReadFile(filepath.Join(r.root, f)) //nolint:gosec // repo file
		if want, ok := fresh[f]; !ok || rerr != nil || !bytes.Equal(cur, want) {
			stale = append(stale, f)
		}
	}
	for f := range fresh {
		if !seen[f] {
			stale = append(stale, f)
		}
	}
	sort.Strings(stale)
	return stale, out, nil
}

func placeFile(root, tmp, rel string, copyIt bool) error {
	dst := filepath.Join(tmp, rel)
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	src := filepath.Join(root, rel)
	if !copyIt {
		return os.Symlink(src, dst)
	}
	b, err := os.ReadFile(src) //nolint:gosec // repo file
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644) //nolint:gosec // scratch copy
}

// fix regenerates the entry in place when it is stale and records the new state in the cache.
func (r *Runner) fix(ctx context.Context, e *Entry) Result {
	res := r.check(ctx, e)
	if res.Status != stStale {
		return res
	}
	start := time.Now()
	if len(e.Run) == 0 || e.Kind != kindGenerator {
		res.Status, res.Detail = stFailed, "no run command to fix with"
		return res
	}
	argv, err := r.argv(ctx, e.Run)
	if err != nil {
		res.Status, res.Detail = stFailed, firstLines(err.Error(), 6)
		return res
	}
	if out, err := r.exec(ctx, r.root, argv); err != nil {
		res.Status, res.Detail = stFailed, firstLines(out, 6)
		return res
	}
	if key, err := r.key(ctx, e); err == nil && r.set.CacheOn {
		writeCache(e.ID, cacheRecord{Key: key, Outputs: r.outputsHash(e)}, r.set.cacheMaxBytes())
	}
	res.Status, res.Dur = stFixed, res.Dur+time.Since(start)
	res.Detail = "rewrote " + strings.Join(res.Stale, ", ")
	return res
}

// runAll processes ids in parallel up to Jobs; in fix mode a generator waits for the generators it reads from.
func (r *Runner) runAll(ctx context.Context, ids []string, fix bool) []Result {
	edges := r.m.graph(r.files)
	done := map[string]chan struct{}{}
	for _, id := range ids {
		done[id] = make(chan struct{})
	}
	sem := make(chan struct{}, r.set.Jobs)
	results := make([]Result, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(done[id])
			if fix {
				for _, ed := range edges {
					if ed.To == id {
						if ch, ok := done[ed.From]; ok {
							<-ch
						}
					}
				}
			}
			sem <- struct{}{}
			defer func() { <-sem }()
			e := r.m.byID(id)
			if fix {
				results[i] = r.fix(ctx, e)
			} else {
				results[i] = r.check(ctx, e)
			}
		}()
	}
	wg.Wait()
	return results
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " | ")
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
