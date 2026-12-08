package placement

import (
	"fmt"
	"slices"
)

// DatabaseHolder is a node that already holds a database, with the zone recorded for it.
type DatabaseHolder struct {
	NodeID string
	Zone   string
}

// PickDatabaseCopyNode picks the node for one more copy of a database. The first
// holder is the writer. No two holders ever share a zone, so a node without a
// zone label is never eligible.
func PickDatabaseCopyNode(cands []Candidate, req Request, holders []DatabaseHolder) (Decision, error) {
	// ref: 208b8834f61c
	zones := map[string]bool{}
	nodes := map[string]bool{}
	peers := make([]string, 0, len(holders))
	for i, h := range holders {
		nodes[h.NodeID] = true
		peers = append(peers, h.NodeID)
		known := false
		if h.Zone != "" {
			zones[h.Zone], known = true, true
		}
		// A node relabeled since the copy was made blocks both zones.
		if at := slices.IndexFunc(cands, func(c Candidate) bool { return c.ID == h.NodeID }); at >= 0 {
			if z := ZoneOf(cands[at].Labels); z != "" {
				zones[z], known = true, true
			}
		}
		if !known {
			role := "a copy"
			if i == 0 {
				role = "the primary"
			}
			return Decision{}, fmt.Errorf("%w: the zone of %s (node %q) is unknown, label that node first", ErrNoEligibleNode, role, h.NodeID)
		}
	}
	if len(holders) == 0 {
		return Decision{}, fmt.Errorf("%w: the database has no primary node to spread away from", ErrNoEligibleNode)
	}

	req.Peers = peers
	d := newDecision(cands, req)
	for i := range d.Considered {
		e := &d.Considered[i]
		if !e.Eligible {
			continue
		}
		zone := ZoneOf(cands[i].Labels)
		switch {
		case nodes[e.NodeID]:
			e.Reason = "already holds this database"
		case zone == "":
			e.Reason = "no zone label"
		case zones[zone]:
			e.Reason = "zone " + zone + " already holds this database"
		default:
			continue
		}
		e.Eligible = false
		d.Rejected = append(d.Rejected, Rejection{NodeID: e.NodeID, Reason: e.Reason})
	}
	applyZones(cands, d.Considered)
	zs := newZoneSpread(cands, d.Considered, req.Peers)
	ranked := rankZones(d.Considered, zs)
	if len(ranked) == 0 {
		return d, fmt.Errorf("%w for a database copy in another zone: %s", ErrNoEligibleNode, summarize(d.Rejected))
	}
	d.NodeID = ranked[0].NodeID
	d.Why = explainWinner(ranked, false, zs.active)
	if ranked[0].Unverified {
		d.Warnings = append(d.Warnings, "capacity is unknown on the chosen node, so the fit could not be verified")
	}
	return d, nil
}
