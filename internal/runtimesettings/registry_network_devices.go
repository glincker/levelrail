package runtimesettings

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

const (
	keyNetworkDevicesInterval = "network.devices.check_interval"
	keyNetworkDevicesTimeout  = "network.devices.check_timeout"
	keyNetworkDevicesPorts    = "network.devices.check_ports"
	keyNetworkDevicesWorkers  = "network.devices.check_workers"
	keyNetworkDevicesMax      = "network.devices.max"
	keyNetworkDevicesOffline  = "network.devices.offline_alert_after"
)

func portItemCheck(item string) error {
	if n, err := strconv.Atoi(item); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("%q must be a port from 1 to 65535", item)
	}
	return nil
}

func init() {
	Register(Definition{
		Key: keyNetworkDevicesInterval, Category: CategoryNetworking, Kind: KindDuration, Default: "1m",
		Env: "APP_NETWORK_DEVICES_CHECK_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Network devices: check interval",
		Description: "How often each added network device is checked for an answer, from 10s to 1h.",
	})
	Register(Definition{
		Key: keyNetworkDevicesTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "3s",
		Env: "APP_NETWORK_DEVICES_CHECK_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(200*time.Millisecond, 30*time.Second),
		Title:       "Network devices: check timeout",
		Description: "How long one device check waits for an answer, from 200ms to 30s.",
	})
	Register(Definition{
		Key: keyNetworkDevicesPorts, Category: CategoryNetworking, Kind: KindStringList, Default: "80:443:22:53",
		Env: "APP_NETWORK_DEVICES_CHECK_PORTS", Apply: ApplyLive, CheckItem: portItemCheck,
		Title:       "Network devices: check ports",
		Description: "TCP ports tried for a device added without a port or admin URL. An answer or a refusal on any of them means online.",
	})
	Register(Definition{
		Key: keyNetworkDevicesOffline, Category: CategoryNetworking, Kind: KindDuration, Default: "10m",
		Env: "APP_ATTENTION_DEVICE_OFFLINE_AFTER", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Network devices: raise offline after",
		Description: "How long a device must give no answer before it is listed on Status, from 1m to 24h.",
	})
	for _, k := range []struct {
		key, env, def, title, desc string
		floor, ceil                int
	}{
		{keyNetworkDevicesWorkers, "APP_NETWORK_DEVICES_CHECK_WORKERS", "8", "Network devices: parallel checks", "Devices checked at the same time.", 1, 64},
		{keyNetworkDevicesMax, "APP_NETWORK_DEVICES_MAX", "100", "Network devices: limit", "Most network devices that can be added.", 1, 1000},
	} {
		Register(Definition{
			Key: k.key, Category: CategoryNetworking, Kind: KindInt, Default: k.def,
			Env: k.env, Apply: ApplyLive, CheckValue: intRangeCheck(k.floor, k.ceil),
			Title: k.title, Description: k.desc,
		})
	}
}

// NetworkDeviceChecks is how network devices are checked.
type NetworkDeviceChecks struct {
	Interval, Timeout   time.Duration
	OfflineAfter        time.Duration
	Ports               []string
	Workers, MaxDevices int
}

// NetworkDeviceChecks reads the current check settings.
func (s *Service) NetworkDeviceChecks(ctx context.Context) NetworkDeviceChecks {
	return NetworkDeviceChecks{
		OfflineAfter: s.Duration(ctx, keyNetworkDevicesOffline),
		Interval:     s.Duration(ctx, keyNetworkDevicesInterval),
		Timeout:      s.Duration(ctx, keyNetworkDevicesTimeout),
		Ports:        s.List(ctx, keyNetworkDevicesPorts),
		Workers:      s.Int(ctx, keyNetworkDevicesWorkers),
		MaxDevices:   s.Int(ctx, keyNetworkDevicesMax),
	}
}
