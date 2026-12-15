package cloudflarehub

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Provider is the provider name every Cloudflare inventory row carries.
const Provider = "cloudflare"

// Inventory kinds. Later areas add their kind here and one fetcher in the registry.
const (
	KindZones      = "zones"
	KindDNSRecords = "dns_records"
	KindTunnels    = "tunnels"
)

// InventoryStore is the inventory persistence the syncer and the API need; *store.DB implements it.
type InventoryStore interface {
	ApplyHubSync(ctx context.Context, sc store.HubScope, kind string, items []store.HubInventoryInput, covered []string, now time.Time) (store.HubSyncCounts, error)
	StartHubSyncRun(ctx context.Context, sc store.HubScope, batch, kind string, now time.Time) (string, error)
	FinishHubSyncRun(ctx context.Context, id, status string, counts map[string]int, errText string, now time.Time) error
	LatestHubSyncRuns(ctx context.Context, sc store.HubScope) ([]store.HubSyncRun, time.Time, error)
	LastHubSyncAt(ctx context.Context, sc store.HubScope, kind string) (time.Time, error)
	ListHubInventory(ctx context.Context, sc store.HubScope, f store.HubInventoryFilter) ([]store.HubInventoryItem, int, error)
	GetHubInventory(ctx context.Context, sc store.HubScope, kind, id string) (store.HubInventoryItem, error)
	HubInventoryCounts(ctx context.Context, sc store.HubScope) (map[string]store.HubKindCount, int, error)
	AdoptHubDrift(ctx context.Context, sc store.HubScope, kind, id string, now time.Time) error
	IgnoreHubDrift(ctx context.Context, sc store.HubScope, kind, id string) error
	ClearHubDrift(ctx context.Context, sc store.HubScope, kind, id string) error
}

// InventoryZones serves zones from the inventory while the last zone sync is younger than MaxAge
// and falls back to the live source otherwise.
type InventoryZones struct {
	Store    InventoryStore
	Scope    store.HubScope
	MaxAge   time.Duration
	Fallback ZoneSource
	Now      func() time.Time
}

func (z InventoryZones) cached(ctx context.Context) ([]Zone, bool) {
	// ref: 241d2ad7dd19
	if z.Store == nil || z.MaxAge <= 0 {
		return nil, false
	}
	last, err := z.Store.LastHubSyncAt(ctx, z.Scope, KindZones)
	now := time.Now
	if z.Now != nil {
		now = z.Now
	}
	if err != nil || last.IsZero() || now().Sub(last) >= z.MaxAge {
		return nil, false
	}
	items, _, err := z.Store.ListHubInventory(ctx, z.Scope, store.HubInventoryFilter{Kind: KindZones, Limit: 500})
	if err != nil || len(items) == 0 {
		return nil, false
	}
	out := make([]Zone, 0, len(items))
	for _, it := range items {
		var zone Zone
		if json.Unmarshal(it.Data, &zone) != nil {
			return nil, false
		}
		out = append(out, zone)
	}
	return out, true
}

// List implements ZoneSource.
func (z InventoryZones) List(ctx context.Context) ([]Zone, error) {
	if zones, ok := z.cached(ctx); ok {
		return zones, nil
	}
	return z.Fallback.List(ctx)
}

// Get implements ZoneSource; a miss in the cache asks the live source.
func (z InventoryZones) Get(ctx context.Context, idOrName string) (Zone, error) {
	if zones, ok := z.cached(ctx); ok {
		if i := slices.IndexFunc(zones, func(c Zone) bool { return c.ID == idOrName || c.Name == idOrName }); i >= 0 {
			return zones[i], nil
		}
	}
	return z.Fallback.Get(ctx, idOrName)
}
