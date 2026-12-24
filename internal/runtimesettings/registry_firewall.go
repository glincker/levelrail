package runtimesettings

import (
	"context"
	"time"
)

// KeyFirewallConfirmWindow is how long a dashboard or CLI port restriction waits for confirmation.
const KeyFirewallConfirmWindow = "firewall.confirm_window"

// KeyFirewallStatHosts caps how many hosts the ingress firewall keeps traffic counters for.
const KeyFirewallStatHosts = "firewall.stat_hosts"

const (
	minFirewallStatHosts     = 8
	maxFirewallStatHosts     = 1024
	minFirewallConfirmWindow = 10 * time.Second
	maxFirewallConfirmWindow = 10 * time.Minute
)

func init() {
	Register(Definition{
		Key: KeyFirewallConfirmWindow, Category: CategorySecurity, Kind: KindDuration, Default: "60s",
		Env: "APP_FIREWALL_CONFIRM_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(minFirewallConfirmWindow, maxFirewallConfirmWindow),
		Title:       "Firewall: confirm window",
		Description: "How long a port restriction applied from the dashboard or CLI stays before it is rolled back unless someone confirms it, from 10s to 10m. The next restriction uses a changed value.",
	})
	registerLimit(Definition{
		Key: KeyFirewallStatHosts, Category: CategorySecurity, Default: "64",
		Env: "APP_FIREWALL_MAX_STAT_HOSTS", Apply: ApplyLive,
		Title:       "Firewall: hosts with their own traffic counters",
		Description: "How many app and platform hosts the Firewall page counts separately, from 8 to 1024. Each one uses about 130 KB of memory for 24 hours of counters. Hosts past the cap are added up together. A changed value applies to the next new host.",
	}, minFirewallStatHosts, maxFirewallStatHosts)
}

// FirewallConfirmWindow reads the confirm window, forced into its safe range.
func (s *Service) FirewallConfirmWindow(ctx context.Context) time.Duration {
	return clampDuration(s.Duration(ctx, KeyFirewallConfirmWindow), minFirewallConfirmWindow, maxFirewallConfirmWindow)
}
