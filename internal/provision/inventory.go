package provision

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// Read-only inventory errors. Provider text never leaves this package, so callers can
// show these values without echoing request ids, subscription ids or account names.
var (
	ErrInventoryDenied      = errors.New("provision: the credential may not list this resource")
	ErrInventoryUnavailable = errors.New("provision: the provider could not be read")
)

// CloudResource is one listed resource, reduced to fields safe to show in a dashboard.
type CloudResource struct {
	Name     string `json:"name"`
	Group    string `json:"group,omitempty"`
	Location string `json:"location,omitempty"`
	Type     string `json:"type,omitempty"`
	State    string `json:"state,omitempty"`
	SizeGB   int    `json:"size_gb,omitempty"`
	// Power is running, stopped or a transition word; empty when the provider did not say.
	Power string `json:"power,omitempty"`
}

// RegionCount is how many listed items sit in one region or location.
type RegionCount struct {
	Region string `json:"region"`
	Count  int    `json:"count"`
}

// InventoryLimits caps one listing so a huge account cannot tie up a request.
type InventoryLimits struct {
	MaxItems int
	// MaxGroups above zero lists the whole Azure subscription, from at most that many
	// resource groups; zero keeps the listing to the credential's own group.
	MaxGroups int
}

// InventoryList is one capped listing; Truncated says more existed than MaxItems.
type InventoryList struct {
	Items     []CloudResource `json:"items"`
	Truncated bool            `json:"truncated"`
	// Regions counts the returned items per location, so it covers the capped list only.
	Regions []RegionCount `json:"regions"`
}

// withRegions fills the per-location counts from the items, largest first.
func (l InventoryList) withRegions() InventoryList {
	idx := map[string]int{}
	l.Regions = []RegionCount{}
	for _, it := range l.Items {
		r := strings.ToLower(it.Location)
		if r == "" {
			continue
		}
		if i, ok := idx[r]; ok {
			l.Regions[i].Count++
			continue
		}
		idx[r] = len(l.Regions)
		l.Regions = append(l.Regions, RegionCount{Region: r, Count: 1})
	}
	sort.SliceStable(l.Regions, func(i, j int) bool {
		if l.Regions[i].Count != l.Regions[j].Count {
			return l.Regions[i].Count > l.Regions[j].Count
		}
		return l.Regions[i].Region < l.Regions[j].Region
	})
	return l
}

func refuseRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// classifyInventoryErr drops provider text and keeps only denied or unavailable.
func classifyInventoryErr(err error) error {
	if err == nil {
		return nil
	}
	var pe *ProviderError
	if errors.As(err, &pe) && (pe.Status == http.StatusUnauthorized || pe.Status == http.StatusForbidden) {
		return ErrInventoryDenied
	}
	return ErrInventoryUnavailable
}

// lastSegment returns the part after the final slash of a resource URL.
func lastSegment(u string) string {
	if i := strings.LastIndex(u, "/"); i >= 0 {
		return u[i+1:]
	}
	return u
}

// pageWalk calls fetch until it reports no next page, MaxItems is reached or a page adds nothing.
func pageWalk(ctx context.Context, lim InventoryLimits, fetch func(ctx context.Context, cursor string) ([]CloudResource, string, error)) (InventoryList, error) {
	l, err := pageWalkRaw(ctx, lim, fetch)
	if err != nil {
		return l, err
	}
	return l.withRegions(), nil
}

func pageWalkRaw(ctx context.Context, lim InventoryLimits, fetch func(ctx context.Context, cursor string) ([]CloudResource, string, error)) (InventoryList, error) {
	out := InventoryList{Items: []CloudResource{}}
	next := ""
	for {
		items, n, err := fetch(ctx, next)
		if err != nil {
			return InventoryList{}, classifyInventoryErr(err)
		}
		for _, it := range items {
			if len(out.Items) >= lim.MaxItems {
				out.Truncated = true
				return out, nil
			}
			out.Items = append(out.Items, it)
		}
		if n == "" || len(items) == 0 {
			return out, nil
		}
		if len(out.Items) >= lim.MaxItems {
			out.Truncated = true
			return out, nil
		}
		next = n
	}
}

var errForeignNextLink = fmt.Errorf("provision: next link points at another host")
