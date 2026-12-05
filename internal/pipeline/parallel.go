package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
)

// Matrix names a parallel job adds to each shard; the index is 1 based.
const (
	shardIndexVar = "node_index"
	shardTotalVar = "node_total"
)

// DefaultMaxParallel applies when no settings reader is wired.
const DefaultMaxParallel = 16

func (e *Engine) maxParallel(ctx context.Context) int {
	// ref: ccab9e37dede
	if f := e.cfg.MaxParallel; f != nil {
		return f(ctx)
	}
	return DefaultMaxParallel
}

// shards splits each combination into n instances; n below 2 leaves them as they are.
func shards(combos []Combo, n int) []Combo {
	if n < 2 {
		return combos
	}
	out := make([]Combo, 0, len(combos)*n)
	for _, c := range combos {
		for i := 1; i <= n; i++ {
			s := Combo{shardIndexVar: strconv.Itoa(i), shardTotalVar: strconv.Itoa(n)}
			maps.Copy(s, c)
			out = append(out, s)
		}
	}
	return out
}

// shardEnv sets CI_NODE_INDEX and CI_NODE_TOTAL for a job that declares parallel.
func shardEnv(env map[string]string, jd *Job, matrixJSON string) {
	if jd.Parallel < 1 {
		return
	}
	var c Combo
	_ = json.Unmarshal([]byte(matrixJSON), &c)
	env["CI_NODE_INDEX"] = firstNonEmpty(c[shardIndexVar], "1")
	env["CI_NODE_TOTAL"] = firstNonEmpty(c[shardTotalVar], "1")
}

// testHistoryKey drops the shard from a job key, so a test keeps its history when it moves between shards.
func testHistoryKey(jd *Job, jobKey, matrixJSON string) string {
	var c Combo
	if jd == nil || jd.Parallel < 2 || json.Unmarshal([]byte(matrixJSON), &c) != nil {
		return jobKey
	}
	delete(c, shardIndexVar)
	delete(c, shardTotalVar)
	return ComboKey(baseJobName(jobKey), c)
}

// parallelProblem explains why a job's parallel setting is invalid, or returns "".
func parallelProblem(jd *Job) string {
	if jd.TestSplit != nil && (jd.Parallel < 1 || strings.TrimSpace(jd.TestSplit.List) == "") {
		return "test_split needs parallel and a list command"
	}
	if jd.Parallel == 0 {
		return ""
	}
	if jd.Parallel < 0 {
		return "parallel must be 1 or more"
	}
	combos, err := jd.Matrix.Expand()
	if err != nil {
		return ""
	}
	if jd.Parallel > MaxMatrixCombinations/len(combos) {
		return fmt.Sprintf("parallel times the matrix is more than %d jobs", MaxMatrixCombinations)
	}
	for _, c := range combos {
		_, index := c[shardIndexVar]
		_, total := c[shardTotalVar]
		if index || total {
			return fmt.Sprintf("matrix names %s and %s are reserved when parallel is set", shardIndexVar, shardTotalVar)
		}
	}
	return ""
}
