package runtimesettings

import (
	"context"
	"strconv"
	"time"
)

const (
	keyPortMappingPorts   = "network.port_mapping.ports"
	keyPortMappingLease   = "network.port_mapping.lease"
	keyPortMappingTimeout = "network.port_mapping.timeout"
)

func init() {
	// ref: 65af91b8d08f
	Register(Definition{
		Key: keyPortMappingPorts, Category: CategoryNetworking, Kind: KindStringList, Default: "80:443",
		Env: "APP_PORT_MAPPING_PORTS", Apply: ApplyLive, CheckItem: portItemCheck,
		Title: "Router ports: ports", Description: "TCP ports the router is asked to forward to this server.",
	})
	// The floor is above the hourly renewal, so a lease never lapses between two renewals.
	Register(Definition{
		Key: keyPortMappingLease, Category: CategoryNetworking, Kind: KindDuration, Default: "3h",
		Env: "APP_PORT_MAPPING_LEASE", Apply: ApplyLive, CheckValue: durationRangeCheck(2*time.Hour, 24*time.Hour),
		Title: "Router ports: lease", Description: "How long the router keeps a forward before it must be renewed.",
	})
	Register(Definition{
		Key: keyPortMappingTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "1s",
		Env: "APP_PORT_MAPPING_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(200*time.Millisecond, 5*time.Second),
		Title: "Router ports: answer timeout", Description: "How long one request waits for the router.",
	})
}

// PortMapping is how router forwards are requested.
type PortMapping struct {
	Ports          []int
	Lease, Timeout time.Duration
}

// PortMapping reads the current router forward settings.
func (s *Service) PortMapping(ctx context.Context) PortMapping {
	out := PortMapping{Lease: s.Duration(ctx, keyPortMappingLease), Timeout: s.Duration(ctx, keyPortMappingTimeout)}
	for _, p := range s.List(ctx, keyPortMappingPorts) {
		if n, err := strconv.Atoi(p); err == nil {
			out.Ports = append(out.Ports, n)
		}
	}
	return out
}
