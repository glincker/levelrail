package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAttentionCopyUnhealthyAfter     = "APP_ATTENTION_COPY_UNHEALTHY_AFTER"
	defaultAttentionCopyUnhealthyAfter = 10 * time.Minute
)

type copySeenKey struct {
	rt             *Router
	database, node string
}

// copyFirstSeen times transient states here, because updated_at moves on every observation.
// A restart starts the wait again.
var copyFirstSeen = struct {
	sync.Mutex
	at map[copySeenKey]time.Time
}{at: map[copySeenKey]time.Time{}}

// unhealthyCopies returns, per database, the replica worth reporting now.
func (rt *Router) unhealthyCopies(copies []store.DatabaseCopy, now time.Time) map[string]store.DatabaseCopy {
	// ref: 553f925bba57
	after := envDuration(envAttentionCopyUnhealthyAfter, defaultAttentionCopyUnhealthyAfter)
	worst := map[string]store.DatabaseCopy{}
	waiting := map[copySeenKey]bool{}
	copyFirstSeen.Lock()
	defer copyFirstSeen.Unlock()
	for _, c := range copies {
		switch c.State {
		case store.DatabaseCopySeedingFailed, store.DatabaseCopyNeedsReseed:
			worst[c.DatabaseName] = c
		case store.DatabaseCopyLagging, store.DatabaseCopyDisconnected, store.DatabaseCopyUnreachable:
			key := copySeenKey{rt, c.DatabaseName, c.NodeID}
			waiting[key] = true
			since, ok := copyFirstSeen.at[key]
			if !ok {
				since = now
				copyFirstSeen.at[key] = since
			}
			if _, taken := worst[c.DatabaseName]; !taken && now.Sub(since) >= after {
				worst[c.DatabaseName] = c
			}
		}
	}
	for key := range copyFirstSeen.at {
		if key.rt == rt && !waiting[key] {
			delete(copyFirstSeen.at, key)
		}
	}
	return worst
}

// databaseCopyAttentionItems reports read copies that no longer give the database redundancy.
func (rt *Router) databaseCopyAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	lister, ok := rt.databases.(interface {
		ListReplicaDatabaseCopies(ctx context.Context) ([]store.DatabaseCopy, error)
	})
	if !ok {
		return nil
	}
	ctx := r.Context()
	copies, err := lister.ListReplicaDatabaseCopies(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list database copies failed", slog.String("error", err.Error()))
		return nil
	}
	worst := rt.unhealthyCopies(copies, now)
	if len(worst) == 0 {
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for name, c := range worst {
		if !canSee(name) {
			continue
		}
		it := feedItem(attention.Warning, attention.KindDatabaseCopyBroken, name,
			"The read copy in zone "+c.Zone+" is "+c.State+", so it gives no redundancy.",
			map[string]string{"state": c.State, "zone": c.Zone, "node": rt.onNode(c).NodeID})
		it.Title = "Read copy of " + name + " is not healthy"
		it.Action = "Remove the read copy and add it again, from this row or from the database page."
		it.Link = "/databases/" + name
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
