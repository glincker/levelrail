package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// TestSplit gives each shard of a parallel job its own part of a test list.
type TestSplit struct {
	// List is a shell command that prints one test file or test name per line.
	List string `yaml:"list" json:"list"`
}

// Files written into the workspace for a split job.
const (
	splitDir      = "/workspace/.ci-split"
	splitListFile = splitDir + "/tests.txt"
	splitEnvFile  = splitDir + "/split.env"
	// maxSplitTests bounds a list; a longer one fails the step, nothing is cut.
	maxSplitTests = 50000
)

type testSplitStore interface {
	TrustedPipelineTestTimings(ctx context.Context, pipelineID, jobKey, excludeRun string) ([]store.PipelineTestTiming, error)
	SharePipelineTestSplit(ctx context.Context, runID, splitKey string, plan store.PipelineTestSplit, now time.Time) (store.PipelineTestSplit, error)
}

// splitWeights matches listed tests to past timings by name, class or suite. A
// listed file also matches its dotted module form (tests/test_a.py, tests.test_a).
func splitWeights(tests []string, timings []store.PipelineTestTiming) map[string]int64 {
	// ref: 40484fb90dd3
	byName, byClass, bySuite := map[string]int64{}, map[string]int64{}, map[string]int64{}
	for _, t := range timings {
		d := max(t.DurationMS, 1)
		byName[t.Name] += d
		byClass[t.Class] += d
		bySuite[t.Suite] += d
	}
	out := map[string]int64{}
	for _, test := range tests {
		trimmed := strings.TrimPrefix(test, "./")
		module := strings.ReplaceAll(strings.TrimSuffix(trimmed, path.Ext(trimmed)), "/", ".")
		for _, key := range []string{test, trimmed, module} {
			if d := cmp.Or(byName[key], byClass[key], bySuite[key]); d > 0 {
				out[test] = d
				break
			}
		}
	}
	return out
}

// planSplit balances tests over total shards by weight, longest first. Tests without a
// weight count as the median one. With no weights at all the split is by count.
func planSplit(tests []string, weights map[string]int64, total int) store.PipelineTestSplit {
	total = max(total, 1)
	sorted := slices.Clone(tests)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	plan := store.PipelineTestSplit{Shards: make(map[string]int, len(sorted))}
	var known []int64
	for _, t := range sorted {
		if w, ok := weights[t]; ok {
			known = append(known, w)
		}
	}
	if len(known) == 0 {
		for i, t := range sorted {
			plan.Shards[t] = i%total + 1
		}
		return plan
	}
	plan.Timed = true
	slices.Sort(known)
	median := max(known[len(known)/2], 1)
	weight := func(t string) int64 {
		if w, ok := weights[t]; ok {
			return w
		}
		return median
	}
	slices.SortStableFunc(sorted, func(a, b string) int { return cmp.Compare(weight(b), weight(a)) })
	load := make([]int64, total)
	count := make([]int, total)
	for _, t := range sorted {
		best := 0
		for i := 1; i < total; i++ {
			if load[i] < load[best] || (load[i] == load[best] && count[i] < count[best]) {
				best = i
			}
		}
		load[best] += weight(t)
		count[best]++
		plan.Shards[t] = best + 1
	}
	return plan
}

// shardTests picks shard index's tests. A test the plan does not know (the list changed
// between shards) goes to a shard chosen by its name, so it still runs.
func shardTests(tests []string, plan store.PipelineTestSplit, index, total int) []string {
	total = max(total, 1)
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tests {
		if seen[t] {
			continue
		}
		seen[t] = true
		n, ok := plan.Shards[t]
		if !ok || n < 1 || n > total {
			h := fnv.New32a()
			_, _ = h.Write([]byte(t))
			n = int(uint64(h.Sum32())%uint64(total)) + 1 // #nosec G115 -- total is at least 1
		}
		if n == index {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out
}

// wantsSplit is true for the steps the split must be ready for: test steps and
// run steps that name a CI_SPLIT_ variable, so earlier setup steps run first.
func (jr *jobRun) wantsSplit(kind, script string) bool {
	return jr.jd.TestSplit != nil && (kind == KindTest || (kind == KindRun && strings.Contains(script, "CI_SPLIT_")))
}

// prepareSplit lists the tests in the job container and writes this shard's list and env file.
func (jr *jobRun) prepareSplit(ctx context.Context, k int, cid string, env map[string]string) error {
	env["CI_SPLIT_FILE"], env["CI_SPLIT_ENV"] = splitListFile, splitEnvFile
	if jr.splitCID == cid {
		return nil
	}
	body := "mkdir -p " + splitDir + "\nexec 3>&1\ntrap '[ $? -eq 0 ] || cat " + splitDir + "/list.err >&3' EXIT\n{\n" +
		jr.jd.TestSplit.List + "\n} 2>" + splitDir + "/list.err >" + splitDir + "/all.txt\ntrap - EXIT\ncd /workspace\ncat " + splitDir + "/all.txt"
	tests, err := jr.captureLines(ctx, k, cid, buildScript(env, body))
	if err != nil {
		return fmt.Errorf("test_split.list: %w", err)
	}
	if len(tests) == 0 {
		return errors.New("test_split.list printed no tests")
	}
	var c Combo
	_ = json.Unmarshal([]byte(jr.row.MatrixJSON), &c)
	index, _ := strconv.Atoi(firstNonEmpty(c[shardIndexVar], "1"))
	total, _ := strconv.Atoi(firstNonEmpty(c[shardTotalVar], "1"))
	plan := planSplit(tests, nil, total)
	if st, ok := jr.e.cfg.Store.(testSplitStore); ok {
		key := testHistoryKey(jr.jd, jr.row.Key, jr.row.MatrixJSON)
		timings, err := st.TrustedPipelineTestTimings(ctx, jr.run.PipelineID, key, jr.run.ID)
		if err != nil {
			jr.logJob("test split: past timings unavailable: " + err.Error())
		}
		plan, err = st.SharePipelineTestSplit(ctx, jr.run.ID, key, planSplit(tests, splitWeights(tests, timings), total), jr.e.cfg.Now())
		if err != nil {
			return fmt.Errorf("test split: %w", err)
		}
	}
	mine := shardTests(tests, plan, index, total)
	mode := "count"
	if plan.Timed {
		mode = "timing"
	}
	var sb strings.Builder
	sb.WriteString(": > " + splitListFile + "\n")
	for _, t := range mine {
		sb.WriteString("printf '%s\\n' " + shellQuote(t) + " >> " + splitListFile + "\n")
	}
	envText := fmt.Sprintf("CI_NODE_TESTS=%s\nCI_NODE_TEST_COUNT=%d\nCI_SPLIT_MODE=%s\n", shellQuote(strings.Join(mine, " ")), len(mine), mode)
	sb.WriteString("printf '%s' " + shellQuote(envText) + " > " + splitEnvFile)
	if _, err := jr.captureLines(ctx, k, cid, buildScript(nil, sb.String())); err != nil {
		return fmt.Errorf("test split: write shard files: %w", err)
	}
	jr.splitCID = cid
	jr.logJob(fmt.Sprintf("test split: shard %d of %d runs %d of %d tests, split by %s", index, total, len(mine), len(tests), mode))
	return nil
}

// captureLines runs a script and returns its output lines without logging them,
// unless it fails.
func (jr *jobRun) captureLines(ctx context.Context, k int, cid, script string) ([]string, error) {
	rc, err := jr.rt.ExecWithInput(ctx, cid, []string{"sh", "-s"}, strings.NewReader(script))
	if err != nil {
		return nil, fmt.Errorf("exec: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = rc.Close() })
	defer func() {
		stop()
		_ = rc.Close()
	}()
	var lines []string
	over := false
	err = readLines(rc, func(line string) {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case len(lines) >= maxSplitTests:
			over = true
		default:
			lines = append(lines, line)
		}
	})
	if err != nil {
		for _, l := range lines {
			jr.sink.Line(k, "stdout", l)
		}
		return nil, err
	}
	if over {
		return nil, fmt.Errorf("more than %d lines", maxSplitTests)
	}
	return lines, nil
}
