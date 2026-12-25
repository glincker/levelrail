// Package pluginuses lists what still depends on one plugin, so it is not removed blind.
package pluginuses

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// Source names reported in Report.NotChecked.
const (
	SourceChannels      = "channels"
	SourceRules         = "rules"
	SourceDeployTargets = "deploy_targets"
	SourceRoutes        = "routes"
	SourceOnCall        = "on_call"
	SourceDNS           = "dns"
	SourceServers       = "servers"
	SourcePanels        = "panels"
)

// Sources reads what may point at a plugin. A nil or failing source is reported as not checked.
type Sources struct {
	Channels      func(context.Context) ([]alerting.NotificationChannel, error)
	Rules         func(context.Context) ([]alerting.Rule, error)
	DeployTargets func(context.Context) ([]alerting.DeployTarget, error)
	Routes        func(context.Context) ([]store.AlertRoute, error)
	OnCall        func(context.Context) ([]store.OnCallSchedule, error)
	DNSChoice     func(context.Context) (string, error)
	Servers       func(context.Context) ([]store.NodeProvision, error)
	// BuiltinProvider reports a provider id the control plane serves without a plugin.
	BuiltinProvider func(string) bool
}

// Rule is an alert rule that delivers through the plugin.
type Rule struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	App  string `json:"app"`
}

// Channel is a notification channel of the plugin's kind and what is routed to it. It never carries the destination.
type Channel struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Enabled     bool     `json:"enabled"`
	Rules       []Rule   `json:"rules"`
	DeployApps  []string `json:"deploy_apps"`
	Routes      []string `json:"routes"`
	OnCall      []string `json:"on_call"`
	DeviceLogin bool     `json:"device_login"`
}

// Server is a server the plugin created that is not known to be gone.
type Server struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	NodeID string `json:"node_id"`
	// ConfirmedAt is when the status was last read from the provider.
	ConfirmedAt time.Time `json:"confirmed_at"`
}

// Report is everything found. Panels are information only and do not count as use.
type Report struct {
	Plugin      string    `json:"plugin"`
	Kind        string    `json:"kind"`
	Channels    []Channel `json:"channels"`
	InlineRules []Rule    `json:"inline_rules"`
	DNSProvider bool      `json:"dns_provider"`
	Servers     []Server  `json:"servers"`
	Panels      []string  `json:"panels"`
	NotChecked  []string  `json:"not_checked"`
	InUse       bool      `json:"in_use"`
	// Fingerprint names what was shown, so a disable or remove can be refused when it changed.
	Fingerprint string `json:"fingerprint"`
}

// Unused is true only when every source was read and none points at the plugin.
func (r Report) Unused() bool { return !r.InUse && len(r.NotChecked) == 0 }

// Find builds the report for one plugin.
func Find(ctx context.Context, name, kind string, panels []string, src Sources) Report {
	// ref: 03bdd6cdc314
	rep := Report{Plugin: name, Kind: kind, Channels: []Channel{}, InlineRules: []Rule{}, Servers: []Server{}, Panels: append([]string{}, panels...), NotChecked: []string{}}
	findChannels(ctx, &rep, src)
	findDNS(ctx, &rep, src)
	findServers(ctx, &rep, src)
	rep.Seal()
	return rep
}

// Seal recomputes InUse and Fingerprint after the report changed.
func (r *Report) Seal() {
	r.InUse = len(r.Channels) > 0 || len(r.InlineRules) > 0 || r.DNSProvider || len(r.Servers) > 0
	r.Fingerprint = fingerprint(*r)
}

func read[T any](ctx context.Context, rep *Report, source string, fn func(context.Context) (T, error)) (T, bool) {
	var zero T
	if fn == nil {
		rep.NotChecked = append(rep.NotChecked, source)
		return zero, false
	}
	v, err := fn(ctx)
	if err != nil {
		rep.NotChecked = append(rep.NotChecked, source)
		return zero, false
	}
	return v, true
}

func appName(resourceID string) string { return strings.TrimPrefix(resourceID, "service:") }

func findChannels(ctx context.Context, rep *Report, src Sources) {
	kind := alerting.NotifyKind(alerting.NotifyPluginPrefix + rep.Plugin)
	index := map[string]int{}
	if all, ok := read(ctx, rep, SourceChannels, src.Channels); ok {
		for _, c := range all {
			if !alerting.IsPluginKind(c.Kind) || alerting.PluginName(c.Kind) != rep.Plugin {
				continue
			}
			index[c.ID] = len(rep.Channels)
			rep.Channels = append(rep.Channels, Channel{ID: c.ID, Name: c.Name, Enabled: c.Enabled, Rules: []Rule{}, DeployApps: []string{}, Routes: []string{}, OnCall: []string{}, DeviceLogin: c.NotifyDeviceLogin || c.NotifyDeviceLoginExpired})
		}
	}
	if rules, ok := read(ctx, rep, SourceRules, src.Rules); ok {
		for _, r := range rules {
			item := Rule{ID: r.ID, Name: r.Name, App: appName(r.ResourceID)}
			for i := range rep.Channels {
				if id := rep.Channels[i].ID; r.ChannelID == id || r.EscalateChannelID == id {
					rep.Channels[i].Rules = append(rep.Channels[i].Rules, item)
				}
			}
			if r.ChannelID == "" && r.NotifyKind == kind {
				rep.InlineRules = append(rep.InlineRules, item)
			}
		}
	}
	if len(rep.Channels) == 0 {
		return
	}
	if targets, ok := read(ctx, rep, SourceDeployTargets, src.DeployTargets); ok {
		for _, t := range targets {
			if i, hit := index[t.ChannelID]; hit {
				rep.Channels[i].DeployApps = append(rep.Channels[i].DeployApps, appName(t.ResourceID))
			}
		}
	}
	if routes, ok := read(ctx, rep, SourceRoutes, src.Routes); ok {
		for _, r := range routes {
			if i, hit := index[r.ChannelID]; hit {
				rep.Channels[i].Routes = append(rep.Channels[i].Routes, r.Name)
			}
		}
	}
	if schedules, ok := read(ctx, rep, SourceOnCall, src.OnCall); ok {
		for _, s := range schedules {
			for _, id := range scheduleChannels(s) {
				if i, hit := index[id]; hit {
					rep.Channels[i].OnCall = append(rep.Channels[i].OnCall, s.Name)
				}
			}
		}
	}
}

func scheduleChannels(s store.OnCallSchedule) []string {
	ids := []string{s.DefaultChannelID}
	for _, m := range s.Members {
		ids = append(ids, m.ChannelID)
	}
	for _, o := range s.Overrides {
		ids = append(ids, o.ChannelID)
	}
	for _, st := range s.Steps {
		ids = append(ids, st.ChannelID)
	}
	sort.Strings(ids)
	return slices.Compact(ids)
}

func findDNS(ctx context.Context, rep *Report, src Sources) {
	if choice, ok := read(ctx, rep, SourceDNS, src.DNSChoice); ok {
		rep.DNSProvider = choice == rep.Plugin
	}
}

func findServers(ctx context.Context, rep *Report, src Sources) {
	// A built-in id is never served by a plugin, whatever the rows say.
	if src.BuiltinProvider != nil && src.BuiltinProvider(rep.Plugin) {
		return
	}
	rows, ok := read(ctx, rep, SourceServers, src.Servers)
	if !ok {
		return
	}
	for _, p := range rows {
		// A failed row with no release time may still hold a server.
		if p.Provider != rep.Plugin || p.Status == store.NodeProvisionStatusDestroyed || !p.ReleasedAt.IsZero() {
			continue
		}
		rep.Servers = append(rep.Servers, Server{ID: p.ID, Name: p.Name, Status: p.Status, NodeID: p.NodeID, ConfirmedAt: p.UpdatedAt})
	}
}

// fingerprint covers identities only: statuses are recomputed live and would refuse for no reason.
func fingerprint(r Report) string {
	var keys []string
	add := func(parts ...string) { keys = append(keys, strings.Join(parts, "\x00")) }
	for _, c := range r.Channels {
		add("channel", c.ID)
		for _, u := range c.Rules {
			add("rule", c.ID, u.ID)
		}
		for _, a := range c.DeployApps {
			add("deploy", c.ID, a)
		}
		for _, n := range c.Routes {
			add("route", c.ID, n)
		}
		for _, n := range c.OnCall {
			add("oncall", c.ID, n)
		}
	}
	for _, u := range r.InlineRules {
		add("inline", u.ID)
	}
	if r.DNSProvider {
		add("dns")
	}
	for _, s := range r.Servers {
		add("server", s.ID)
	}
	for _, n := range r.NotChecked {
		add("unchecked", n)
	}
	sort.Strings(keys)
	sum := sha256.Sum256([]byte(r.Plugin + "\x01" + strings.Join(keys, "\x01")))
	return hex.EncodeToString(sum[:])
}
