package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/hwhealth"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxScrubBody = 1 << 10
	// poolCacheTTL keeps the attention feed from running the pool tools on every poll.
	poolCacheTTL = time.Minute
	scrubKind    = "scrub"
)

// Swapped in tests.
var (
	readStoragePools = hwhealth.CollectPools
	startPoolScrub   = hwhealth.StartScrub
)

var poolCache struct {
	sync.Mutex
	at    time.Time
	pools []hwhealth.Pool
}

func cachedStoragePools(ctx context.Context) []hwhealth.Pool {
	// ref: 6c2006d0d607
	poolCache.Lock()
	defer poolCache.Unlock()
	if time.Since(poolCache.at) >= poolCacheTTL {
		poolCache.pools, poolCache.at = readStoragePools(ctx), time.Now()
	}
	return poolCache.pools
}

type storagePoolsResource struct {
	Supported bool            `json:"supported"`
	Pools     []hwhealth.Pool `json:"pools"`
}

func (rt *Router) registerStoragePoolRoutes(mux *http.ServeMux) {
	// ZFS pools and Btrfs filesystems of one server: state, errors, capacity, last scrub.
	mux.HandleFunc("GET /api/v1/nodes/{id}/storage-pools", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleListStoragePools))
	// Start a scrub of one listed pool.
	mux.HandleFunc("POST /api/v1/nodes/{id}/storage-pools/scrub", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleStartPoolScrub))
}

func (rt *Router) poolNode(w http.ResponseWriter, r *http.Request) (*store.Node, bool) {
	id := r.PathValue("id")
	n, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return nil, false
	} else if err != nil {
		rt.internalError(w, "api: storage pools: load node failed", err, slog.String("node_id", id))
		return nil, false
	}
	return n, true
}

func (rt *Router) handleListStoragePools(w http.ResponseWriter, r *http.Request) {
	n, ok := rt.poolNode(w, r)
	if !ok {
		return
	}
	out := storagePoolsResource{Supported: rt.isLocalNodeRecord(n), Pools: []hwhealth.Pool{}}
	if out.Supported {
		out.Pools = append(out.Pools, cachedStoragePools(r.Context())...)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleStartPoolScrub(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeJSON[struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	}](w, r, maxScrubBody)
	if !ok {
		return
	}
	n, ok := rt.poolNode(w, r)
	if !ok {
		return
	}
	if !rt.isLocalNodeRecord(n) {
		writeError(w, http.StatusConflict, "scrubs can only be started on the control plane server")
		return
	}
	switch err := startPoolScrub(r.Context(), body.Kind, body.Name); {
	case errors.Is(err, hwhealth.ErrUnknownPool):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusAccepted, map[string]string{"name": body.Name, "status": "started"})
	}
}

// scheduleScrubs starts the pool scrubs that are due.
func (rt *Router) scheduleScrubs(ctx context.Context, st diskHealthStore, now time.Time) error {
	every := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyStoragePoolScrubInterval)
	if every <= 0 || rt.localNodeID == "" {
		return nil
	}
	for _, p := range readStoragePools(ctx) {
		last, err := st.LastDiskSelfTest(ctx, rt.localNodeID, p.Name, scrubKind)
		if err != nil {
			return fmt.Errorf("last scrub: %w", err)
		}
		if now.Sub(last) < every {
			continue
		}
		if err := startPoolScrub(ctx, p.Kind, p.Name); err != nil {
			rt.logger.Warn("api: storage pools: scheduled scrub failed", slog.String("pool", p.Name), slog.String("error", err.Error()))
		}
		if err := st.SetDiskSelfTest(ctx, rt.localNodeID, p.Name, scrubKind, now); err != nil {
			return fmt.Errorf("record scrub: %w", err)
		}
	}
	return nil
}

func (rt *Router) storagePoolAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	var items []attention.Item
	for _, p := range cachedStoragePools(r.Context()) {
		if p.Healthy() {
			continue
		}
		detail := fmt.Sprintf("State %s, %d error(s) counted", p.State, p.Errors)
		items = append(items, attention.StoragePoolItem(rt.localNodeID, p.Name, detail, p.Kind == hwhealth.PoolZFS && p.State != "ONLINE"))
	}
	return items
}
