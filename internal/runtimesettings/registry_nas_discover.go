package runtimesettings

import (
	"context"
	"time"
)

const (
	keyNASDiscoverTimeoutSeconds = "nas.discover.timeout_seconds"
	keyNASDiscoverDialTimeoutMS  = "nas.discover.dial_timeout_ms"
	keyNASDiscoverMDNSWindowMS   = "nas.discover.mdns_window_ms"
	keyNASDiscoverWorkers        = "nas.discover.workers"
	keyNASDiscoverMaxHosts       = "nas.discover.max_hosts"
)

func init() {
	// ref: 284e3bf7af79
	for _, k := range []struct {
		key, env, def, title, desc string
		floor, ceil                int
	}{
		{keyNASDiscoverTimeoutSeconds, "APP_NAS_DISCOVER_TIMEOUT_SECONDS", "30", "Network scan: time limit (seconds)", "Longest one NAS and Docker host scan may run. Partial results are returned when it ends.", 5, 120},
		{keyNASDiscoverDialTimeoutMS, "APP_NAS_DISCOVER_DIAL_TIMEOUT_MS", "400", "Network scan: connect timeout (ms)", "How long each port check waits for an answer.", 50, 5000},
		{keyNASDiscoverMDNSWindowMS, "APP_NAS_DISCOVER_MDNS_WINDOW_MS", "2000", "Network scan: name browse window (ms)", "How long the scan listens for mDNS answers.", 200, 10000},
		{keyNASDiscoverWorkers, "APP_NAS_DISCOVER_WORKERS", "64", "Network scan: parallel connections", "Port checks running at the same time.", 1, 256},
		{keyNASDiscoverMaxHosts, "APP_NAS_DISCOVER_MAX_HOSTS", "512", "Network scan: address limit", "Most addresses one scan checks across all attached subnets.", 1, 2048},
	} {
		Register(Definition{
			Key: k.key, Category: CategoryNetworking, Kind: KindInt, Default: k.def,
			Env: k.env, Apply: ApplyLive, CheckValue: intRangeCheck(k.floor, k.ceil),
			Title: k.title, Description: k.desc,
		})
	}
}

// NASDiscoverLimits bounds one network scan.
type NASDiscoverLimits struct {
	Timeout, DialTimeout, MDNSWindow time.Duration
	Workers, MaxHosts                int
}

// NASDiscoverLimits reads the current scan limits.
func (s *Service) NASDiscoverLimits(ctx context.Context) NASDiscoverLimits {
	return NASDiscoverLimits{
		Timeout:     time.Duration(s.Int(ctx, keyNASDiscoverTimeoutSeconds)) * time.Second,
		DialTimeout: time.Duration(s.Int(ctx, keyNASDiscoverDialTimeoutMS)) * time.Millisecond,
		MDNSWindow:  time.Duration(s.Int(ctx, keyNASDiscoverMDNSWindowMS)) * time.Millisecond,
		Workers:     s.Int(ctx, keyNASDiscoverWorkers),
		MaxHosts:    s.Int(ctx, keyNASDiscoverMaxHosts),
	}
}
