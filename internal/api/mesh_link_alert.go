package api

import "context"

// DownMeshLinks feeds the mesh_link_down alert. Mesh off reports no links.
func (rt *Router) DownMeshLinks(ctx context.Context) ([]string, bool, error) {
	// ref: d76c872d9ad0
	if rt.mesh == nil {
		return nil, true, nil
	}
	m, err := rt.meshMatrix(ctx)
	if err != nil {
		return nil, false, err
	}
	names := make(map[string]string, len(m.Nodes))
	for _, n := range m.Nodes {
		names[n.ID] = n.Name
		if n.Name == "" {
			names[n.ID] = n.ID
		}
	}
	var down []string
	known := len(m.Pairs) == 0
	for _, p := range m.Pairs {
		if p.Status != pairUnknown {
			known = true
		}
		if p.Status == pairDown {
			down = append(down, names[p.A]+" to "+names[p.B])
		}
	}
	return down, known, nil
}
