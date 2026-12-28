package runtimesettings

import (
	"context"
	"strconv"
	"time"
)

const (
	keyNetworkScanPorts   = "network.scan.ports"
	keyNetworkScanWorkers = "network.scan.workers"
	keyNetworkScanTimeout = "network.scan.timeout"
	keyNetworkScanMaxTime = "network.scan.max_duration"
)

func init() {
	// ref: ced75092710f
	Register(Definition{
		Key: keyNetworkScanPorts, Category: CategoryNetworking, Kind: KindStringList, Default: "80:443:5000:5001:8006:8080:8123:8443:9000",
		Env: "APP_NETWORK_SCAN_PORTS", Apply: ApplyLive, CheckItem: portItemCheck,
		Title: "Network scan: ports", Description: "Web ports tried on every address during a device scan.",
	})
	Register(Definition{
		Key: keyNetworkScanWorkers, Category: CategoryNetworking, Kind: KindInt, Default: "64",
		Env: "APP_NETWORK_SCAN_WORKERS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 256),
		Title: "Network scan: parallel probes", Description: "Connections attempted at the same time during a device scan.",
	})
	Register(Definition{
		Key: keyNetworkScanTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "500ms",
		Env: "APP_NETWORK_SCAN_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(100*time.Millisecond, 5*time.Second),
		Title: "Network scan: probe timeout", Description: "How long one probe waits for an answer.",
	})
	Register(Definition{
		Key: keyNetworkScanMaxTime, Category: CategoryNetworking, Kind: KindDuration, Default: "45s",
		Env: "APP_NETWORK_SCAN_MAX_DURATION", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Second, 2*time.Minute),
		Title: "Network scan: longest scan", Description: "A scan stops here and returns what it has found.",
	})
}

// NetworkScan is how a device scan runs.
type NetworkScan struct {
	Ports            []int
	Workers          int
	Timeout, MaxTime time.Duration
}

// NetworkScan reads the current scan settings.
func (s *Service) NetworkScan(ctx context.Context) NetworkScan {
	out := NetworkScan{
		Workers: s.Int(ctx, keyNetworkScanWorkers),
		Timeout: s.Duration(ctx, keyNetworkScanTimeout),
		MaxTime: s.Duration(ctx, keyNetworkScanMaxTime),
	}
	for _, p := range s.List(ctx, keyNetworkScanPorts) {
		if n, err := strconv.Atoi(p); err == nil {
			out.Ports = append(out.Ports, n)
		}
	}
	return out
}
