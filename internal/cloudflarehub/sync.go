package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ErrSyncRunning means a sync for this org is already in progress.
var ErrSyncRunning = errors.New("a cloudflare sync is already running")

var syncLocks sync.Map

// AcquireSync takes the per-org sync lock; the caller must call release when it got true.
func AcquireSync(org string) (release func(), ok bool) {
	// ref: acacd1786268
	// ref: 7d20be41a3c8
	m, _ := syncLocks.LoadOrStore(org, &sync.Mutex{})
	mu, _ := m.(*sync.Mutex)
	if !mu.TryLock() {
		return func() {}, false
	}
	return mu.Unlock, true
}

// FetchEnv is what a fetcher may use: the client, the account and the zones already cached.
type FetchEnv struct {
	C         *Console
	AccountID string
	ZoneIDs   func(ctx context.Context) ([]string, error)
}

// FetchResult is what one fetch returned. Covered lists the zones fully fetched, nil for a kind
// that is not zone scoped. A fetcher returns what it has together with ErrRateLimited.
type FetchResult struct {
	Items   []store.HubInventoryInput
	Covered []string
}

// Fetcher reads one kind from Cloudflare.
type Fetcher func(ctx context.Context, env FetchEnv) (FetchResult, error)

type kindFetcher struct {
	kind  string
	fetch Fetcher
}

// inventoryFetchers is the registry, in dependency order: zones before the zone scoped kinds.
var inventoryFetchers = []kindFetcher{
	{KindZones, fetchZones},
	{KindDNSRecords, fetchDNSRecords},
	{KindTunnels, fetchTunnels},
}

// InventoryKinds lists the kinds the syncer knows, in sync order.
func InventoryKinds() []string {
	out := make([]string, 0, len(inventoryFetchers))
	for _, f := range inventoryFetchers {
		out = append(out, f.kind)
	}
	return out
}

func toMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

func fetchZones(ctx context.Context, env FetchEnv) (FetchResult, error) {
	zones, err := env.C.Zones(ctx)
	if err != nil {
		return FetchResult{}, err
	}
	items := make([]store.HubInventoryInput, 0, len(zones))
	for _, z := range zones {
		items = append(items, store.HubInventoryInput{Kind: KindZones, ExternalID: z.ID, ZoneID: z.ID, Name: z.Name, Data: toMap(z)})
	}
	return FetchResult{Items: items}, nil
}

type cfDNSRecord struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Name       string   `json:"name"`
	Content    string   `json:"content"`
	Proxied    bool     `json:"proxied"`
	TTL        int      `json:"ttl"`
	Priority   *int     `json:"priority"`
	Comment    string   `json:"comment"`
	Tags       []string `json:"tags"`
	ModifiedOn string   `json:"modified_on"`
}

func fetchDNSRecords(ctx context.Context, env FetchEnv) (FetchResult, error) {
	zones, err := env.ZoneIDs(ctx)
	if err != nil {
		return FetchResult{}, err
	}
	res := FetchResult{Covered: []string{}}
	for _, zid := range zones {
		recs, err := ListAll[cfDNSRecord](ctx, env.C, "/zones/"+url.PathEscape(zid)+"/dns_records", nil)
		if err != nil {
			return res, err
		}
		for _, r := range recs {
			data := map[string]any{"type": r.Type, "name": r.Name, "content": r.Content, "proxied": r.Proxied, "ttl": r.TTL, "comment": r.Comment}
			if r.Priority != nil {
				data["priority"] = *r.Priority
			}
			if len(r.Tags) > 0 {
				data["tags"] = r.Tags
			}
			res.Items = append(res.Items, store.HubInventoryInput{Kind: KindDNSRecords, ExternalID: r.ID, ZoneID: zid, Name: r.Name, Etag: r.ModifiedOn, Data: data, Marked: HasMarker(r.Comment, r.Tags)})
		}
		res.Covered = append(res.Covered, zid)
	}
	return res, nil
}

type cfTunnel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
	TunType     string `json:"tun_type"`
	RemoteCfg   bool   `json:"remote_config"`
	Connections []struct {
		ID       string `json:"id"`
		ColoName string `json:"colo_name"`
	} `json:"connections"`
}

func fetchTunnels(ctx context.Context, env FetchEnv) (FetchResult, error) {
	if env.AccountID == "" {
		return FetchResult{}, errors.New("cloudflare account id is unknown, recheck the token")
	}
	list, err := ListAll[cfTunnel](ctx, env.C, "/accounts/"+url.PathEscape(env.AccountID)+"/cfd_tunnel", url.Values{"is_deleted": {"false"}})
	if err != nil {
		return FetchResult{}, err
	}
	items := make([]store.HubInventoryInput, 0, len(list))
	for _, t := range list {
		conns := make([]map[string]string, 0, len(t.Connections))
		for _, c := range t.Connections {
			conns = append(conns, map[string]string{"id": c.ID, "colo_name": c.ColoName})
		}
		data := map[string]any{"name": t.Name, "status": t.Status, "created_at": t.CreatedAt, "tun_type": t.TunType, "remote_config": t.RemoteCfg, "connections": conns}
		items = append(items, store.HubInventoryInput{Kind: KindTunnels, ExternalID: t.ID, Name: t.Name, Data: data})
	}
	return FetchResult{Items: items}, nil
}

// Syncer copies Cloudflare objects into the inventory for one org.
type Syncer struct {
	Store     InventoryStore
	Console   *Console
	Scope     store.HubScope
	AccountID string
	Now       func() time.Time
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Run syncs the given kinds (all when empty) under one batch id and returns one run per kind.
// A rate limit stops that kind with status partial; the next sync picks up again.
func (s *Syncer) Run(ctx context.Context, batch string, kinds []string) []store.HubSyncRun {
	out := make([]store.HubSyncRun, 0, len(inventoryFetchers))
	env := FetchEnv{C: s.Console, AccountID: s.AccountID, ZoneIDs: s.zoneIDs}
	for _, kf := range inventoryFetchers {
		if len(kinds) > 0 && !slices.Contains(kinds, kf.kind) {
			continue
		}
		out = append(out, s.runKind(ctx, batch, kf, env))
	}
	return out
}

func (s *Syncer) runKind(ctx context.Context, batch string, kf kindFetcher, env FetchEnv) store.HubSyncRun {
	run := store.HubSyncRun{BatchID: batch, Kind: kf.kind, StartedAt: s.now(), Status: store.HubSyncError, Counts: map[string]int{}}
	id, err := s.Store.StartHubSyncRun(ctx, s.Scope, batch, kf.kind, run.StartedAt)
	if err != nil {
		run.Error = "could not record the run"
		return run
	}
	run.ID = id
	res, ferr := kf.fetch(ctx, env)
	switch {
	case ferr == nil:
		run.Status = store.HubSyncSuccess
	case errors.Is(ferr, ErrRateLimited):
		run.Status = store.HubSyncPartial
		run.Error = ferr.Error()
	default:
		run.Error = ferr.Error()
	}
	// Anything not fully fetched must not delete rows, so only a scoped or complete result is applied.
	if ferr == nil || res.Covered != nil {
		c, aerr := s.Store.ApplyHubSync(ctx, s.Scope, kf.kind, res.Items, res.Covered, s.now())
		run.Counts = map[string]int{"seen": c.Seen, "added": c.Added, "changed": c.Changed, "drifted": c.Drifted, "deleted": c.Deleted}
		if aerr != nil {
			run.Status, run.Error = store.HubSyncError, "could not store the inventory"
		}
	}
	run.FinishedAt = s.now()
	_ = s.Store.FinishHubSyncRun(ctx, id, run.Status, run.Counts, run.Error, run.FinishedAt)
	return run
}

func (s *Syncer) zoneIDs(ctx context.Context) ([]string, error) {
	var ids []string
	for off := 0; ; off += 500 {
		items, total, err := s.Store.ListHubInventory(ctx, s.Scope, store.HubInventoryFilter{Kind: KindZones, Limit: 500, Offset: off})
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			ids = append(ids, it.ExternalID)
		}
		if off+500 >= total {
			return ids, nil
		}
	}
}
