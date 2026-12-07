package api

import (
	"context"

	"github.com/glincker/levelrail/internal/providerpool"
	"github.com/glincker/levelrail/internal/store"
)

// providerLinksByNode reads every link once so a node list costs one query.
func (rt *Router) providerLinksByNode(ctx context.Context) map[string]store.NodeProviderLink {
	// ref: da1618f1541c
	ls, ok := rt.apps.(providerPoolStore)
	if !ok {
		return nil
	}
	rows, err := ls.ListNodeProviderLinks(ctx, "")
	if err != nil {
		return nil
	}
	out := make(map[string]store.NodeProviderLink, len(rows))
	for _, l := range rows {
		out[l.NodeID] = l
	}
	return out
}

// applyProviderLink adds the provider view of a node: the last seen machine state and a warning code when the machine is missing or leaving.
func applyProviderLink(res *nodeResource, links map[string]store.NodeProviderLink) {
	l, ok := links[res.ID]
	if !ok {
		return
	}
	res.ProviderState = l.LastState
	res.ProviderWarning = providerpool.Warning(l.LastState, l.MissingSince != nil)
	res.ProviderMissingSince = l.MissingSince
}
