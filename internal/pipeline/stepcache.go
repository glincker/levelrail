package pipeline

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// stepKeyVersion is mixed into every key so a change of the hashing rules
// starts a fresh keyspace instead of reusing old entries.
const stepKeyVersion = "step-cache-v1"

// Cache states, the same words the run view reports.
const (
	cacheHit     = "hit"
	cachePartial = "partial"
	cacheMiss    = "miss"
)

// jobCacheOutcome is the JSON stored on a job row and read back by the run view.
type jobCacheOutcome struct {
	State     string `json:"state"`
	Key       string `json:"key,omitempty"`
	MissStep  string `json:"miss_step,omitempty"`
	MissCause string `json:"miss_cause,omitempty"`
	Vertices  int    `json:"vertices,omitempty"`
	Cached    int    `json:"cached,omitempty"`
}

// jobCacheWriter is the optional store capability that persists a job's cache outcome.
type jobCacheWriter interface {
	SetPipelineJobCache(ctx context.Context, id, cacheJSON string) error
}

// stepKeyInput is everything that decides a step's cache key. Environment
// values and secret values are never part of it, only names.
type stepKeyInput struct {
	App       string
	Image     string
	Kind      string
	Script    string
	With      map[string]string
	EnvNames  []string
	Paths     []string
	Literal   string
	FilesHash string
	Upstream  []string
}

// stepCacheKey hashes the inputs with length prefixes so fields cannot run together.
func stepCacheKey(in stepKeyInput) string {
	h := sha256.New()
	put := func(label, v string) { _, _ = fmt.Fprintf(h, "%s:%d:%s\n", label, len(v), v) }
	put("v", stepKeyVersion)
	put("app", in.App)
	put("image", in.Image)
	put("kind", in.Kind)
	put("script", in.Script)
	put("literal", in.Literal)
	put("files", in.FilesHash)
	withKeys := make([]string, 0, len(in.With))
	for k := range in.With {
		withKeys = append(withKeys, k)
	}
	sort.Strings(withKeys)
	for _, k := range withKeys {
		put("with."+k, in.With[k])
	}
	for _, n := range sortedUnique(in.EnvNames) {
		put("env", n)
	}
	for _, p := range sortedUnique(in.Paths) {
		put("path", p)
	}
	for _, u := range in.Upstream {
		put("up", u)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sortedUnique(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	w := 0
	for i, s := range out {
		if i == 0 || s != out[i-1] {
			out[w] = s
			w++
		}
	}
	return out[:w]
}

// stepCacheWritable is the trust policy: runs that start from untrusted
// sources (pull requests, runs held for approval) may read the cache but never write it.
func stepCacheWritable(run store.PipelineRun) bool {
	return run.Isolation == "" && run.HoldState == "" && run.TriggerKind != TriggerPullRequest
}

// stepCacheFamily names the group of entries a step's restore keys may fall back to.
func stepCacheFamily(spec *StepCacheSpec, jobKey string, stepIdx int) string {
	if spec.Key != "" {
		return spec.Key
	}
	return fmt.Sprintf("%s-%d", jobKey, stepIdx)
}

// jobCacheTally folds the per-step outcomes of one job into a single state.
type jobCacheTally struct {
	total, hits, partial int
	keys                 []string
	missStep, missCause  string
}

func (t *jobCacheTally) record(key, stepName, state, cause string) {
	t.total++
	t.keys = append(t.keys, key)
	switch state {
	case cacheHit:
		t.hits++
		return
	case cachePartial:
		t.partial++
	}
	if t.missStep == "" {
		t.missStep, t.missCause = stepName, cause
	}
}

func (t *jobCacheTally) result() (jobCacheOutcome, bool) {
	if t.total == 0 {
		return jobCacheOutcome{}, false
	}
	state := cacheMiss
	switch {
	case t.hits == t.total:
		state = cacheHit
	case t.hits+t.partial > 0:
		state = cachePartial
	}
	sum := sha256.Sum256([]byte(strings.Join(t.keys, ",")))
	return jobCacheOutcome{State: state, Key: hex.EncodeToString(sum[:8]), MissStep: t.missStep, MissCause: t.missCause, Vertices: t.total, Cached: t.hits}, true
}

func (jr *jobRun) stepCacheOn() bool {
	return jr.e.cfg.StepCache != nil && jr.e.cfg.StepCacheLimits != nil
}

// stepCacheStep runs before a cacheable step. It returns true when the step
// is satisfied by an exact hit and must not run.
func (jr *jobRun) stepCacheStep(ctx context.Context, k int, p plannedStep, step Step) (string, bool) {
	cfg := jr.e.cfg
	lim := cfg.StepCacheLimits(ctx)
	cid, err := jr.ensureContainer(ctx)
	if err != nil {
		jr.cacheTally.record("", p.Name, cacheMiss, "job container unavailable")
		return "", false
	}
	filesHash, err := jr.hashCacheFiles(ctx, cid, step.Cache.Files, lim.MaxBytes)
	if err != nil {
		jr.sink.Line(k, "stderr", "[cache] input files could not be read, running the step: "+err.Error())
		jr.cacheTally.record("", p.Name, cacheMiss, "input files could not be read")
		return "", false
	}
	key := stepCacheKey(stepKeyInput{
		App: jr.run.AppName, Image: jr.jd.Image, Kind: p.Kind, Script: stepScriptText(step), With: step.With,
		EnvNames: jr.cacheEnvNames(step), Paths: step.Cache.Paths, Literal: step.Cache.Key, FilesHash: filesHash,
		Upstream: jr.upstreamCacheKeys(),
	})
	family := stepCacheFamily(step.Cache, jr.row.Key, k)
	hit, found, ferr := cfg.StepCache.Find(jr.run.AppName, family, key, step.Cache.RestoreKeys, lim.TTL)
	if ferr != nil {
		jr.sink.Line(k, "stderr", "[cache] cache unavailable, running the step: "+ferr.Error())
		jr.cacheTally.record(key, p.Name, cacheMiss, "cache unavailable")
		return key, false
	}
	if !found {
		cause := "no entry for these inputs"
		if !stepCacheWritable(jr.run) {
			cause += " (untrusted run, nothing will be saved)"
		}
		jr.sink.Line(k, "stdout", "[cache] miss "+key[:12])
		jr.cacheTally.record(key, p.Name, cacheMiss, cause)
		return key, false
	}
	if rerr := jr.restoreStepCache(ctx, cid, hit.Entry); rerr != nil {
		jr.sink.Line(k, "stderr", "[cache] restore failed, running the step: "+rerr.Error())
		jr.cacheTally.record(key, p.Name, cacheMiss, "restore failed")
		return key, false
	}
	if hit.Exact {
		jr.sink.Line(k, "stdout", fmt.Sprintf("[cache] hit %s (%d bytes)", key[:12], hit.Entry.SizeBytes))
		jr.cacheTally.record(key, p.Name, cacheHit, "")
		return key, true
	}
	jr.sink.Line(k, "stdout", fmt.Sprintf("[cache] restored older entry from %q, running the step", hit.Entry.Family))
	jr.cacheTally.record(key, p.Name, cachePartial, "restored from a restore key, inputs changed")
	return key, false
}

func stepScriptText(s Step) string {
	if s.Run != "" {
		return s.Run
	}
	return s.With["command"]
}

// cacheEnvNames lists variable names only; values never reach the key.
func (jr *jobRun) cacheEnvNames(step Step) []string {
	var out []string
	for _, m := range []map[string]string{jr.def.Env, jr.jd.Env, step.Env} {
		for n := range m {
			out = append(out, n)
		}
	}
	return append(out, step.Secrets...)
}

// upstreamCacheKeys chains earlier cached steps and needed jobs into the key,
// so a changed dependency changes everything downstream.
func (jr *jobRun) upstreamCacheKeys() []string {
	out := append([]string(nil), jr.cacheTally.keys...)
	for _, o := range jr.all {
		if o.CacheJSON == "" || !containsString(jr.jd.Needs, baseJobName(o.Key)) {
			continue
		}
		var c jobCacheOutcome
		if json.Unmarshal([]byte(o.CacheJSON), &c) == nil && c.Key != "" {
			out = append(out, o.Key+"="+c.Key)
		}
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// hashCacheFiles hashes the content of each declared input path. A missing
// path hashes as missing, so creating it changes the key.
func (jr *jobRun) hashCacheFiles(ctx context.Context, cid string, files []string, maxBytes int64) (string, error) {
	if len(files) == 0 {
		return "", nil
	}
	clean, err := cleanArtifactPaths(files)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, f := range sortedUnique(clean) {
		rc, _, err := jr.rt.CopyFromContainer(ctx, cid, path.Join(workspaceDir, f), maxBytes)
		if err != nil {
			_, _ = fmt.Fprintf(h, "missing:%s\n", f)
			continue
		}
		herr := hashTar(h, f, rc)
		_ = rc.Close()
		if herr != nil {
			return "", herr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hashTar hashes entry names and bodies only, ignoring times and owners so a
// fresh checkout of the same content gives the same hash.
func hashTar(h io.Writer, decl string, r io.Reader) error {
	tr := tar.NewReader(r)
	for {
		hd, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", decl, err)
		}
		_, _ = fmt.Fprintf(h, "entry:%s:%d:%d\n", hd.Name, hd.Typeflag, hd.Size)
		if hd.Typeflag == tar.TypeReg {
			if _, err := io.Copy(h, tr); err != nil { //nolint:gosec // the stream is capped by the runtime copy limit
				return fmt.Errorf("read %s: %w", decl, err)
			}
		}
	}
}

func (jr *jobRun) restoreStepCache(ctx context.Context, cid string, e StepCacheEntry) error {
	rc, err := jr.e.cfg.StepCache.Open(e)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	return jr.rt.CopyToContainer(ctx, cid, workspaceDir, rc, e.SizeBytes)
}

// saveStepCache stores the step's paths after it succeeded. A failure here
// never fails the job; the cache is an optimisation.
func (jr *jobRun) saveStepCache(ctx context.Context, k int, step Step, key string) {
	if key == "" || !stepCacheWritable(jr.run) {
		return
	}
	cfg := jr.e.cfg
	lim := cfg.StepCacheLimits(ctx)
	paths, err := cleanArtifactPaths(step.Cache.Paths)
	if err != nil {
		jr.sink.Line(k, "stderr", "[cache] not saved: "+err.Error())
		return
	}
	cid, err := jr.ensureContainer(ctx)
	if err != nil {
		return
	}
	family := stepCacheFamily(step.Cache, jr.row.Key, k)
	entry, err := cfg.StepCache.Save(jr.run.AppName, family, key, lim.MaxBytes, func(w io.Writer) error {
		gz := gzip.NewWriter(w)
		tw := tar.NewWriter(gz)
		pl := packLimits{MaxUnpacked: lim.MaxBytes, Secrets: jr.mask.values()}
		pk := newPacker(tw, pl)
		for _, p := range paths {
			if err := jr.packOne(ctx, cid, p, pk, pl.streamCap()); err != nil {
				return err
			}
		}
		if err := tw.Close(); err != nil {
			return err
		}
		return gz.Close()
	})
	if err != nil {
		cfg.Logger.Warn("pipeline: step cache save failed", slog.String("run_id", jr.run.ID), slog.String("error", err.Error()))
		jr.sink.Line(k, "stderr", "[cache] not saved: "+cacheSaveReason(err))
		return
	}
	jr.sink.Line(k, "stdout", fmt.Sprintf("[cache] saved %s (%d bytes)", key[:12], entry.SizeBytes))
	if perr := cfg.StepCache.Prune(lim.MaxBytes, lim.TTL); perr != nil {
		cfg.Logger.Warn("pipeline: step cache prune failed", slog.String("error", perr.Error()))
	}
}

func cacheSaveReason(err error) string {
	if errors.Is(err, ErrStepCacheTooLarge) {
		return "entry is larger than the cache size bound"
	}
	var secret errSecretInArtifact
	if errors.As(err, &secret) {
		return "a file holds a secret value"
	}
	return "storage error"
}

// persistCache records the job's cache outcome for the run view and stream.
func (jr *jobRun) persistCache(ctx context.Context) {
	c, ok := jr.cacheTally.result()
	if !ok {
		return
	}
	w, ok := jr.e.cfg.Store.(jobCacheWriter)
	if !ok {
		return
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return
	}
	if err := w.SetPipelineJobCache(ctx, jr.row.ID, string(raw)); err != nil {
		jr.e.cfg.Logger.Warn("pipeline: persist cache outcome failed", slog.String("job_id", jr.row.ID), slog.String("error", err.Error()))
	}
}
