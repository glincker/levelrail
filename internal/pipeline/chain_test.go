package pipeline

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineTriggerValidate(t *testing.T) {
	doc := func(on string) []byte {
		return []byte("version: 1\nname: deploy\non:\n  pipeline: " + on + "\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n")
	}
	for _, tc := range []struct {
		name, on string
		valid    bool
	}{
		{"default status", "{ pipelines: [build] }", true},
		{"both statuses", "{ pipelines: build, status: [succeeded, failed] }", true},
		{"self", "{ pipelines: [deploy] }", false},
		{"no names", "{ pipelines: [] }", false},
		{"bad status", "{ pipelines: [build], status: [cancelled] }", false},
	} {
		def, issues := Validate(doc(tc.on))
		if (len(issues) == 0) != tc.valid {
			t.Errorf("%s: issues = %v, want valid=%v", tc.name, issues, tc.valid)
		}
		if tc.name == "default status" && def != nil {
			warn := UnknownUpstreams(doc(tc.on), def, []string{"other"})
			if len(warn) != 1 || warn[0].Severity != SeverityWarning {
				t.Errorf("warnings = %v", warn)
			}
		}
	}
}

func TestPipelineTriggerChain(t *testing.T) {
	h := newHarness(t, func(string) execResult { return execResult{} })
	h.e.cfg.MaxChainDepth = func(context.Context) int { return 2 }
	save := func(name, on string) store.Pipeline {
		now := time.Now().UTC()
		p, err := h.db.SavePipeline(context.Background(), store.Pipeline{
			ID: "pipe-" + name, AppName: "web", Name: name, Enabled: true, CreatedAt: now, UpdatedAt: now,
			YAML: "version: 1\nname: " + name + "\non:\n  manual: {}\n" + on + "jobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n",
		})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// a and b start each other, so only the depth limit ends the chain.
	a := save("a", "  pipeline: { pipelines: [b] }\n")
	save("b", "  pipeline: { pipelines: [a] }\n")
	first := h.start(a, StartOptions{})
	h.done(first.ID)

	runs := func(id string) []store.PipelineRun {
		var out []store.PipelineRun
		active, err := h.db.ListActivePipelineRuns(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range active {
			if r.PipelineID == id {
				out = append(out, r)
			}
		}
		return out
	}
	second := runs("pipe-b")
	if len(second) != 1 || len(runs("pipe-a")) != 0 {
		t.Fatalf("downstream runs: b=%d a=%d", len(second), len(runs("pipe-a")))
	}
	u, ok := UpstreamOf(second[0])
	if !ok || u.RunID != first.ID || u.Depth != 1 || second[0].TriggerActor != "pipeline:a" {
		t.Fatalf("upstream = %+v actor=%q", u, second[0].TriggerActor)
	}
	h.done(second[0].ID)
	third := runs("pipe-a")
	if len(third) != 1 {
		t.Fatalf("depth 2 runs = %d", len(third))
	}
	h.done(third[0].ID)
	if n := len(runs("pipe-b")); n != 0 {
		t.Fatalf("chain past the limit started %d runs", n)
	}
	// A saved name that differs from the file's name gets past validation, so the engine refuses it too.
	now := time.Now().UTC()
	self, err := h.db.SavePipeline(context.Background(), store.Pipeline{
		ID: "pipe-self", AppName: "web", Name: "own", Enabled: true, CreatedAt: now, UpdatedAt: now,
		YAML: "version: 1\nname: other\non:\n  manual: {}\n  pipeline: { pipelines: [own] }\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	h.done(h.start(self, StartOptions{}).ID)
	if n := len(runs("pipe-self")); n != 0 {
		t.Fatalf("self trigger started %d runs", n)
	}
}

func TestDownstreamFollowsChainsOnce(t *testing.T) {
	pipe := func(name, on, steps string) store.Pipeline {
		return store.Pipeline{ID: "pipe-" + name, AppName: "web", Name: name, Enabled: true,
			YAML: "version: 1\nname: " + name + "\non:\n  manual: {}\n" + on + "jobs:\n  a:\n    image: alpine:3\n    steps:\n" + steps}
	}
	echo := "      - run: echo ok\n"
	src := pipe("test", "  pipeline: { pipelines: [undo] }\n", echo)
	other := pipe("other", "  pipeline: { pipelines: [test] }\n", echo)
	other.AppName = "api"
	off := pipe("off", "  pipeline: { pipelines: [test] }\n", echo)
	off.Enabled = false
	pipes := []store.Pipeline{
		src, other, off,
		pipe("ship", "  pipeline: { pipelines: [test] }\n", "      - uses: deploy\n        with: {\"service\": \"shop-prod\", image: nginx}\n      - uses: notify\n        with: { app: told, message: hi }\n"),
		pipe("undo", "  pipeline: { pipelines: [ship], status: [failed] }\n", "      - uses: rollback\n"),
	}
	chain, readable := Downstream(pipes, src)
	var names, targets []string
	for _, c := range chain {
		names = append(names, c.Pipeline.Name)
		targets = append(targets, DeployTargets(c.Def, "web")...)
	}
	// undo starts test again, so the cycle ends with the source itself.
	if !readable || !slices.Equal(names, []string{"ship", "undo", "test"}) || !slices.Equal(targets, []string{"shop-prod", "web"}) {
		t.Fatalf("chain = %v targets = %v readable = %v", names, targets, readable)
	}
	if _, readable := Downstream(append(pipes, store.Pipeline{ID: "bad", AppName: "web", Name: "bad", Enabled: true, YAML: "jobs: ["}), src); readable {
		t.Fatal("an unreadable pipeline must be reported")
	}
}
