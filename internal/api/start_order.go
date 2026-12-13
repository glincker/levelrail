package api

import (
	"context"
	"net/http"
	"sort"

	"github.com/glincker/levelrail/internal/startorder"
)

type startOrderResource struct {
	// Stages run in order; everything inside one stage can start together.
	Stages [][]string `json:"stages"`
}

// handleGetStartOrder handles GET /api/v1/start-order: the install wide boot order built from each
// app's start-after list, so a stack of app, database and worker reads as ordered groups.
func (rt *Router) handleGetStartOrder(w http.ResponseWriter, r *http.Request) {
	// ref: 0f69e84fc5ce
	st, ok := rt.apps.(interface {
		ListStartAfter(ctx context.Context) (map[string][]startorder.Ref, error)
	})
	if !ok {
		writeError(w, http.StatusNotImplemented, "start-after is not available")
		return
	}
	declared, err := st.ListStartAfter(r.Context())
	if err != nil {
		rt.internalError(w, "api: start order", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: start order: list apps", err)
		return
	}
	graph := startorder.Graph{}
	seen := map[startorder.Ref]bool{}
	var nodes []startorder.Ref
	add := func(n startorder.Ref) {
		if !seen[n] {
			seen[n] = true
			nodes = append(nodes, n)
		}
	}
	for _, s := range svcs {
		add(startorder.App(s.Name))
	}
	for app, refs := range declared {
		self := startorder.App(app)
		graph[self] = refs
		for _, ref := range refs {
			add(ref)
		}
	}
	out := startOrderResource{Stages: [][]string{}}
	for _, level := range graph.StartLevels(nodes) {
		names := startorder.Strings(level)
		sort.Strings(names)
		out.Stages = append(out.Stages, names)
	}
	writeJSON(w, http.StatusOK, out)
}
