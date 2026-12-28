package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/hostdisk"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	envAttentionDiskUnusedEvery     = "APP_ATTENTION_DISK_UNUSED_EVERY"
	defaultAttentionDiskUnusedEvery = 10 * time.Minute
)

type diskUnusedState struct {
	mu   sync.Mutex
	host hostdisk.Host
	at   time.Time
	plan hostdisk.Plan
}

// SetDiskHost turns on the unused disk space feed item. Unset, the feed never reads the machine.
func (rt *Router) SetDiskHost(h hostdisk.Host) { rt.diskUnused.host = h }

// diskUnusedAttentionItems is root only, like the other rows that show host details.
func (rt *Router) diskUnusedAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: b56de6aea582
	s := &rt.diskUnused
	if s.host == nil || rt.runtimeSettings == nil || !hasAbility(abilities, AbilityRoot) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at.IsZero() || now.Sub(s.at) >= envDuration(envAttentionDiskUnusedEvery, defaultAttentionDiskUnusedEvery) {
		minUnused := int64(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyNodesDiskGrowMinUnused)) << 20
		plan, err := hostdisk.Inspect(r.Context(), s.host, minUnused)
		if err != nil {
			rt.logger.Debug("api: attention feed: disk layout not readable", slog.String("error", err.Error()))
		}
		s.at, s.plan = now, plan
	}
	if !s.plan.CanGrow {
		return nil
	}
	node := rt.localNodeID
	if node == "" {
		node = NodeGuardrailLocalID
	}
	mib := strconv.FormatInt(s.plan.UnusedBytes>>20, 10)
	it := feedItem(attention.Warning, attention.KindDiskUnused, node, mib+" MiB on "+s.plan.Device+" is not used yet.",
		map[string]string{"node": node, "mib": mib})
	it.Link = "/nodes/" + node
	return []attention.Item{it}
}
