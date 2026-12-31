package mcptools

import (
	"encoding/json"
	goflag "flag"
	"os"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
)

var updateAgentModes = goflag.Bool("update-agent-modes", false, "rewrite web/src/lib/agentModes.gen.json")

const agentModesFile = "../../web/src/lib/agentModes.gen.json"

// agentModeCount describes what the dashboard's config for one mode loads.
type agentModeCount struct {
	// Tools and Tokens are the listing at session start, All* after every toolset is on.
	// Every experimental feature is on (see TestMain), so a default server lists fewer.
	Tools     int `json:"tools"`
	Tokens    int `json:"tokens"`
	AllTools  int `json:"allTools"`
	AllTokens int `json:"allTokens"`
}

func agentModeCounts(t *testing.T) map[string]agentModeCount {
	t.Helper()
	measure := func(o Options) (int, int) {
		o.OmitOutputSchemas = true
		tools := listAll(t, o)
		return len(tools), (estimateTokens(t, tools) + 50) / 100 * 100
	}
	out := map[string]agentModeCount{}
	for _, p := range Profiles() {
		var c agentModeCount
		c.Tools, c.Tokens = measure(Options{Mode: ModeStandard, Profile: p})
		c.AllTools, c.AllTokens = c.Tools, c.Tokens
		out[p] = c
	}
	for _, m := range []Mode{ModeReadOnly, ModeStandard, ModeFull} {
		var c agentModeCount
		c.Tools, c.Tokens = measure(Options{Mode: m, Dynamic: true})
		c.AllTools, c.AllTokens = measure(Options{Mode: m})
		out[string(m)] = c
	}
	return out
}

func TestAgentModeCountsFile(t *testing.T) {
	got := agentModeCounts(t)
	if *updateAgentModes {
		b, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(agentModesFile, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(agentModesFile)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]agentModeCount{}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	// Token estimates move with every description edit, so only tool counts must match exactly.
	for mode, g := range got {
		w := want[mode]
		if g.Tools != w.Tools || g.AllTools != w.AllTools {
			t.Errorf("%s: %d/%d tools, %s says %d/%d: run go test ./internal/mcptools -run TestAgentModeCountsFile -update-agent-modes",
				mode, g.Tools, g.AllTools, agentModesFile, w.Tools, w.AllTools)
		}
	}
}

func TestAgentModeCountsIncludeGatedTools(t *testing.T) {
	b, err := os.ReadFile(agentModesFile)
	if err != nil {
		t.Fatal(err)
	}
	recorded := map[string]agentModeCount{}
	if err := json.Unmarshal(b, &recorded); err != nil {
		t.Fatal(err)
	}
	experimental.Set()
	defer experimental.Set(experimental.All()...)
	gated := 0
	for name, m := range toolTable {
		if f, ok := experimentalFeature(name, m); ok && !experimental.Enabled(f) && !m.WriteGated() {
			gated++
		}
	}
	if gated == 0 {
		t.Fatal("no gated tools: drop the note that the recorded counts include them")
	}
	want := recorded[string(ModeFull)].AllTools - gated
	if got := len(listAll(t, Options{Mode: ModeFull})); got != want {
		t.Errorf("full mode with features off lists %d tools, want the recorded count minus %d gated = %d", got, gated, want)
	}
}
