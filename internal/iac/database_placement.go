package iac

import (
	"context"
	"fmt"
)

// databaseNode is the declared placement.node of a Database, or "".
func databaseNode(f map[string]any) string {
	// ref: 0af5951405ea
	m, _ := f["placement"].(map[string]any)
	return stringField(m, "node")
}

// databaseNodeID resolves a declared node name; a name that is missing or not
// unique fails the item, since the database would land on the wrong server.
func (p *planner) databaseNodeID(r *Resource, name string) (id string, ok bool) {
	if name == "" {
		return "", true
	}
	if err, denied := p.st.denied["nodes"]; denied {
		p.failCode(r, CodePermissionDenied, "nodes are not readable to place the database: %v", err)
		return "", false
	}
	found := 0
	for nid, n := range p.st.nodeNames {
		if n == name {
			id = nid
			found++
		}
	}
	switch found {
	case 1:
		return id, true
	case 0:
		p.failCode(r, CodeInvalidDocument, "node %q does not exist; join it first", name)
	default:
		p.failCode(r, CodeInvalidDocument, "more than one node is named %q; rename one", name)
	}
	return "", false
}

// loadDatabaseNodes reads node names for an export of placed databases. A
// caller that cannot read them gets a warning and the placement is left out.
func (e *exporter) loadDatabaseNodes(ctx context.Context, l loader) {
	placed := false
	for _, db := range e.st.databases {
		placed = placed || db.NodeID != ""
	}
	// A node name means nothing on another install.
	if !placed || e.opts.Portable {
		return
	}
	var all []wireNode
	if err := l.get(ctx, "/api/v1/nodes", &all); err != nil {
		e.warns = append(e.warns, fmt.Sprintf("database placement was left out: nodes could not be read (%v)", err))
		return
	}
	for _, n := range all {
		e.st.nodeNames[n.ID] = n.Name
	}
}
