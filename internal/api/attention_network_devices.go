package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kindDeviceCert    = "network_device_cert"
	kindDeviceOffline = "network_device_offline"
)

func (rt *Router) networkDeviceAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 0ba3ee9624a1
	if rt.networkDevices == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	// Network gear is instance wide, a team-only caller does not see it.
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: network device visibility failed", slog.String("error", err.Error()))
		return nil
	}
	if !member {
		return nil
	}
	devices, err := rt.networkDevices.ListNetworkDevices(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list network devices failed", slog.String("error", err.Error()))
		return nil
	}
	// A short blip is not news.
	after := rt.runtimeSettings.NetworkDeviceChecks(r.Context()).OfflineAfter
	var items []attention.Item
	for _, d := range devices {
		if it, ok := rt.deviceCertItem(d, now); ok {
			items = append(items, it)
		}
		if it, ok := deviceOfflineItem(d, now, after); ok {
			items = append(items, it)
		}
		items = append(items, rt.deviceSNMPItems(r.Context(), d)...)
	}
	return items
}

func (rt *Router) deviceCertItem(d store.NetworkDevice, now time.Time) (attention.Item, bool) {
	status := rt.networkDeviceCertStatus(d, now)
	if status == "" {
		return attention.Item{}, false
	}
	date := d.CertExpiresAt[:len(time.DateOnly)]
	severity, verb := attention.Warning, "ends"
	if status == deviceCertExpired {
		severity, verb = attention.Critical, "ended"
	}
	it := feedItem(severity, kindDeviceCert, d.Name, "The certificate at "+d.Address+" "+verb+" on "+date+".",
		map[string]string{"device": d.ID, "date": date})
	it.Title = "Certificate of " + d.Name + " " + verb + " on " + date
	it.Action = "Open the homelab page and renew the certificate on the device"
	it.Link = "/homelab"
	it.Class = attention.ClassIncident
	return it, true
}

func deviceOfflineItem(d store.NetworkDevice, now time.Time, after time.Duration) (attention.Item, bool) {
	if d.Status != store.NetworkDeviceOffline {
		return attention.Item{}, false
	}
	since := d.LastOnlineAt
	if since == "" {
		since = d.CreatedAt
	}
	if at, err := time.Parse(time.RFC3339, since); err == nil && now.Sub(at) < after {
		return attention.Item{}, false
	}
	it := feedItem(attention.Warning, kindDeviceOffline, d.Name, "No answer from "+d.Address+".",
		map[string]string{"device": d.ID})
	it.Title = d.Name + " is offline"
	it.Action = "Open the homelab page, then check the power and cabling of the device"
	it.Link = "/homelab"
	it.Class = attention.ClassIncident
	return it, true
}
