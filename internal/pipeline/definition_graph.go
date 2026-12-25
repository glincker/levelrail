package pipeline

import "sort"

// GraphNode is one job of a definition as drawn in the read-only graph.
type GraphNode struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Stage string   `json:"stage,omitempty"`
	Depth int      `json:"depth"`
	Needs []string `json:"needs"`
	Steps []string `json:"steps"`
	// Node and RunsOn say where the job must run; both empty leaves it to the build placement.
	Node   string   `json:"node,omitempty"`
	RunsOn []string `json:"runs_on,omitempty"`
	// Services are the names of the job's service containers.
	Services []string `json:"services,omitempty"`
	// SourceSteps are the steps as written, set only for graphs of a YAML file.
	SourceSteps []string `json:"source_steps,omitempty"`
}

// DefinitionGraph is a definition's jobs and the needs edges between them.
type DefinitionGraph struct {
	Stages []string    `json:"stages"`
	Nodes  []GraphNode `json:"nodes"`
}

// WithSourceSteps fills each node's as written steps from the file.
func (g DefinitionGraph) WithSourceSteps(data []byte) DefinitionGraph {
	steps := SourceSteps(data)
	for i := range g.Nodes {
		g.Nodes[i].SourceSteps = steps[g.Nodes[i].Key]
	}
	return g
}

// BuildGraph lays a validated definition out by dependency depth. Unknown
// needs are dropped here since Validate reports them.
func BuildGraph(def *Definition) DefinitionGraph {
	// ref: e3637968c580
	keys := make([]string, 0, len(def.Jobs))
	for k := range def.Jobs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	depth := map[string]int{}
	var depthOf func(k string, seen map[string]bool) int
	depthOf = func(k string, seen map[string]bool) int {
		if d, ok := depth[k]; ok {
			return d
		}
		if seen[k] {
			return 0
		}
		seen[k] = true
		d := 0
		for _, n := range def.Jobs[k].Needs {
			if def.Jobs[n] != nil && n != k {
				d = max(d, depthOf(n, seen)+1)
			}
		}
		depth[k] = d
		return d
	}
	g := DefinitionGraph{Stages: append([]string{}, def.Stages...), Nodes: make([]GraphNode, 0, len(keys))}
	for _, k := range keys {
		j := def.Jobs[k]
		needs := []string{}
		for _, n := range j.Needs {
			if def.Jobs[n] != nil && n != k {
				needs = append(needs, n)
			}
		}
		steps := []string{}
		for _, s := range j.Steps {
			steps = append(steps, s.DisplayName())
		}
		var services []string
		for _, s := range j.Services {
			services = append(services, s.Name)
		}
		name := j.Name
		if name == "" {
			name = k
		}
		g.Nodes = append(g.Nodes, GraphNode{Key: k, Name: name, Stage: j.Stage, Depth: depthOf(k, map[string]bool{}), Needs: needs, Steps: steps, Node: j.Node, RunsOn: j.RunsOn, Services: services})
	}
	sort.SliceStable(g.Nodes, func(i, j int) bool { return g.Nodes[i].Depth < g.Nodes[j].Depth })
	return g
}
