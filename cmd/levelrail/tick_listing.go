package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

// tickListing answers many prefix queries from one container listing, so a
// collector tick over N services costs one daemon call per node, not N.
type tickListing struct {
	rt     docker.Runtime
	all    []docker.ContainerState
	loaded bool
}

func (t *tickListing) load(ctx context.Context) error {
	if t.loaded {
		return nil
	}
	all, err := t.rt.ListByPrefix(ctx, "")
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	t.all, t.loaded = all, true
	return nil
}

func (t *tickListing) withPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	if err := t.load(ctx); err != nil {
		return nil, err
	}
	var out []docker.ContainerState
	for _, cs := range t.all {
		if strings.HasPrefix(cs.Name, prefix) {
			out = append(out, cs)
		}
	}
	return out, nil
}

// byName answers an exact name lookup from the same listing; nil means no such container.
func (t *tickListing) byName(ctx context.Context, name string) (*docker.ContainerState, error) {
	if err := t.load(ctx); err != nil {
		return nil, err
	}
	for i := range t.all {
		if t.all[i].Name == name {
			return &t.all[i], nil
		}
	}
	return nil, nil
}

// listingFor returns the node's shared listing, creating it on first use.
func listingFor(listings map[string]*tickListing, nodeID string, rt docker.Runtime) *tickListing {
	l := listings[nodeID]
	if l == nil {
		l = &tickListing{rt: rt}
		listings[nodeID] = l
	}
	return l
}
