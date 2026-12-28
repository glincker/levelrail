package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/nas/truenas"
	"github.com/glincker/levelrail/internal/nas/unraid"
	"github.com/glincker/levelrail/internal/proxmox"
	"github.com/glincker/levelrail/internal/redfish"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	applianceLink = "/homelab"
	// A warning on fewer samples than this has not lasted.
	hostIOMinSamples = 3
)

// applianceState keeps the last read of every appliance, so the attention feed never calls one.
type applianceState struct {
	sync.RWMutex
	items map[string][]attention.Item
}

// refreshApplianceItems re-reads every source. A failed read keeps the previous items, so nothing resolves unseen.
func (rt *Router) refreshApplianceItems(ctx context.Context, now time.Time) {
	// ref: 3ede798f94bc
	rt.appliances.RLock()
	old := rt.appliances.items
	rt.appliances.RUnlock()
	next := map[string][]attention.Item{}
	read := func(source string, fn func() ([]attention.Item, error)) {
		items, err := fn()
		switch {
		case errors.Is(err, errNotConnected):
		case err != nil:
			rt.logger.Warn("api: appliance check failed", slog.String("source", source), slog.String("error", err.Error()))
			next[source] = old[source]
		default:
			next[source] = items
		}
	}
	read("proxmox", func() ([]attention.Item, error) { return rt.proxmoxItems(ctx, now) })
	read("truenas", func() ([]attention.Item, error) { return rt.truenasItems(ctx) })
	read("unraid", func() ([]attention.Item, error) { return rt.unraidItems(ctx) })
	if rt.nodes != nil {
		nodes, err := rt.nodes.ListNodes(ctx)
		if err != nil {
			rt.logger.Warn("api: appliance check: list nodes failed", slog.String("error", err.Error()))
			return
		}
		for _, n := range nodes {
			read("bmc:"+n.ID, func() ([]attention.Item, error) { return rt.bmcItems(ctx, n.ID, n.Name) })
			read("hostio:"+n.ID, func() ([]attention.Item, error) { return rt.hostIOItems(ctx, n.ID, n.Name, now) })
		}
	}
	rt.appliances.Lock()
	rt.appliances.items = next
	rt.appliances.Unlock()
}

func (rt *Router) proxmoxItems(ctx context.Context, now time.Time) ([]attention.Item, error) {
	cfg, err := rt.proxmoxConfig(ctx)
	if err != nil {
		return nil, err
	}
	out, err := rt.proxmoxClient(ctx, cfg).Backups(ctx,
		rt.runtimeSettings.Duration(ctx, runtimesettings.KeyProxmoxStaleAfter),
		rt.runtimeSettings.Int(ctx, runtimesettings.KeyProxmoxTaskLimit), now)
	if err != nil {
		return nil, err
	}
	var items []attention.Item
	for _, g := range out.Guests {
		if g.State != proxmox.BackupFailed && g.State != proxmox.BackupStale {
			continue
		}
		detail := "The newest backup is out of date."
		if g.State == proxmox.BackupFailed {
			detail = "The last backup failed. " + g.LastError
		}
		items = append(items, attention.ApplianceItem(attention.Warning, attention.KindProxmoxBackup, strconv.Itoa(g.VMID), g.Name,
			strings.TrimSpace(detail), applianceLink, map[string]string{"vmid": strconv.Itoa(g.VMID), "state": g.State}))
	}
	return items, nil
}

func (rt *Router) truenasItems(ctx context.Context) ([]attention.Item, error) {
	cfg, err := loadConnection[truenas.Config](ctx, rt, truenasSecretsService)
	if err != nil {
		return nil, err
	}
	var out truenas.Overview
	err = rt.withTrueNAS(ctx, cfg, func(ctx context.Context, s *truenas.Session) error {
		var err error
		out, err = s.Overview(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	severity, problems := attention.Warning, []string{}
	for _, a := range out.Alerts {
		switch strings.ToUpper(a.Level) {
		case "INFO", "NOTICE":
			continue
		case "CRITICAL", "ALERT", "EMERGENCY":
			severity = attention.Critical
		}
		problems = append(problems, a.Formatted)
	}
	return nasProblemItems("truenas", cfg.Host, severity, problems), nil
}

func (rt *Router) unraidItems(ctx context.Context) ([]attention.Item, error) {
	cfg, err := loadConnection[unraid.Config](ctx, rt, unraidSecretsService)
	if err != nil {
		return nil, err
	}
	out, err := unraid.Read(ctx, cfg, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyUnraidTimeout))
	if err != nil {
		return nil, err
	}
	return nasProblemItems("unraid", cfg.URL, attention.Warning, out.Problems), nil
}

func nasProblemItems(source, subject, severity string, problems []string) []attention.Item {
	if len(problems) == 0 {
		return nil
	}
	return []attention.Item{attention.ApplianceItem(severity, attention.KindNASProblem, source, subject,
		strings.Join(problems, "; "), applianceLink, map[string]string{"source": source})}
}

func (rt *Router) bmcItems(ctx context.Context, nodeID, name string) ([]attention.Item, error) {
	cfg, err := loadConnection[redfish.Config](ctx, rt, bmcSecretsPrefix+nodeID)
	if err != nil {
		return nil, err
	}
	st, err := redfish.New(cfg, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyRedfishTimeout)).Read(ctx, 0)
	if err != nil {
		return nil, err
	}
	var bad []string
	if strings.EqualFold(st.Health, "Critical") {
		bad = append(bad, "system health")
	}
	for _, s := range st.Sensors {
		if strings.EqualFold(s.Health, "Critical") {
			bad = append(bad, s.Name)
		}
	}
	if len(bad) == 0 {
		return nil, nil
	}
	return []attention.Item{attention.ApplianceItem(attention.Critical, attention.KindBMCFault, nodeID, name,
		"Critical: "+strings.Join(bad, ", "), "/nodes/"+nodeID, map[string]string{"node_id": nodeID})}, nil
}

func (rt *Router) hostIOItems(ctx context.Context, nodeID, name string, now time.Time) ([]attention.Item, error) {
	if rt.telemetry == nil {
		return nil, nil
	}
	metrics, err := rt.hostIOMetrics(ctx, nodeID, now)
	if err != nil {
		return nil, err
	}
	var bad []string
	for _, m := range metrics {
		if m.Warn && len(m.Values) >= hostIOMinSamples {
			bad = append(bad, fmt.Sprintf("%s %.0f (limit %d)", m.Metric, m.Average, m.Threshold))
		}
	}
	if len(bad) == 0 {
		return nil, nil
	}
	return []attention.Item{attention.ApplianceItem(attention.Warning, attention.KindHostIO, nodeID, name,
		strings.Join(bad, "; "), "/nodes/"+nodeID, map[string]string{"node_id": nodeID})}, nil
}

// applianceAttentionItems is for instance admins: every source is behind a root route.
func (rt *Router) applianceAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	rt.appliances.RLock()
	defer rt.appliances.RUnlock()
	var items []attention.Item
	for _, found := range rt.appliances.items {
		items = append(items, found...)
	}
	slices.SortFunc(items, func(a, b attention.Item) int { return strings.Compare(a.ID, b.ID) })
	return items
}
