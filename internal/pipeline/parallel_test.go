package pipeline

import "testing"

func TestParallelShards(t *testing.T) {
	jd := &Job{Parallel: 3}
	got := shards([]Combo{{"go": "1"}}, jd.Parallel)
	if len(got) != 3 || got[2][shardIndexVar] != "3" || got[2][shardTotalVar] != "3" || got[2]["go"] != "1" {
		t.Fatalf("shards = %v", got)
	}
	env := map[string]string{}
	shardEnv(env, jd, `{"node_index":"2","node_total":"3"}`)
	if env["CI_NODE_INDEX"] != "2" || env["CI_NODE_TOTAL"] != "3" {
		t.Fatalf("env = %v", env)
	}
	if key := testHistoryKey(jd, "t[go=1,node_index=2,node_total=3]", `{"go":"1","node_index":"2","node_total":"3"}`); key != "t[go=1]" {
		t.Fatalf("history key = %q", key)
	}
}

func TestParallelDefinition(t *testing.T) {
	doc := "name: p\njobs:\n  test:\n    image: alpine\n    parallel: 4\n    services:\n      - name: db\n        image: postgres:16\n    steps:\n      - run: echo $CI_NODE_INDEX\n"
	if _, err := Parse([]byte(doc)); err != nil {
		t.Fatalf("parse: %v", err)
	}
	for name, jd := range map[string]*Job{
		"too many": {Parallel: MaxMatrixCombinations + 1},
		"negative": {Parallel: -1},
		"reserved": {Parallel: 2, Matrix: &Matrix{Vars: map[string]StringList{shardIndexVar: {"a"}}}},
	} {
		if parallelProblem(jd) == "" {
			t.Errorf("%s: expected a problem", name)
		}
	}
}
