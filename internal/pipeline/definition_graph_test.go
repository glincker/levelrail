package pipeline

import "testing"

func TestBuildGraphDepths(t *testing.T) {
	def, issues := Validate([]byte("version: 1\nname: g\njobs:\n  test:\n    image: alpine\n    steps:\n      - run: echo t\n  build:\n    image: alpine\n    needs: [test]\n    steps:\n      - run: echo b\n  ship:\n    image: alpine\n    needs: [build, test]\n    steps:\n      - run: echo s\n"))
	if len(issues) > 0 {
		t.Fatalf("issues: %v", issues)
	}
	g := BuildGraph(def)
	got := map[string]int{}
	for _, n := range g.Nodes {
		got[n.Key] = n.Depth
	}
	if got["test"] != 0 || got["build"] != 1 || got["ship"] != 2 {
		t.Fatalf("depths = %v", got)
	}
	if g.Nodes[0].Key != "test" || len(g.Nodes[2].Needs) != 2 {
		t.Fatalf("nodes = %+v", g.Nodes)
	}
}
