package cdn

import (
	"context"
	"slices"
	"strings"
)

// Purge kinds a provider can clear by, besides the app hostname purge.
const (
	KindURLs       = "urls"
	KindTags       = "tags"
	KindHosts      = "hosts"
	KindPrefixes   = "prefixes"
	KindEverything = "everything"
)

// Purge sources, so the history says which part of Levelrail asked for it.
const (
	SourceHub    = "hub"
	SourceApp    = "app"
	SourceDeploy = "deploy"
)

// BatchSize is the most values Cloudflare takes in one purge call.
const BatchSize = 30

// Kinds lists the purge kinds in a stable order.
var Kinds = []string{KindURLs, KindTags, KindHosts, KindPrefixes, KindEverything}

// Spec is one purge request: a kind and its values. Everything has no values.
type Spec struct {
	Kind   string
	Values []string
}

// Count is how many items the purge names; purge everything counts as one.
func (s Spec) Count() int {
	// ref: 0722f3b8fd1b
	if s.Kind == KindEverything {
		return 1
	}
	return len(s.Values)
}

// Batches splits the values into provider sized calls; everything is one call with no values.
func (s Spec) Batches() [][]string {
	if s.Kind == KindEverything {
		return [][]string{nil}
	}
	var out [][]string
	for batch := range slices.Chunk(s.Values, BatchSize) {
		out = append(out, batch)
	}
	return out
}

// SpecPurger clears one batch of a purge kind in a zone, given by its id.
type SpecPurger interface {
	PurgeSpec(ctx context.Context, zoneID, kind string, batch []string) error
}

// RunSpec sends every batch of s, stops at the first failure and returns how many batches went through.
func RunSpec(ctx context.Context, p SpecPurger, zoneID string, s Spec) (int, error) {
	done := 0
	for _, b := range s.Batches() {
		if err := p.PurgeSpec(ctx, zoneID, s.Kind, b); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// ZoneKey is the history key of a zone's purges, so hub, app and deploy purges share one list.
func ZoneKey(zoneName string) string {
	return "zone:" + strings.ToLower(strings.TrimSuffix(zoneName, "."))
}
