package runtimesettings

// CPU alert setting keys. A cpu_pressure rule with its own threshold or duration overrides these.
const (
	KeyCPUAlertHostPercent      = "alerts.cpu_host_percent"
	KeyCPUAlertHostMinutes      = "alerts.cpu_host_minutes"
	KeyCPUAlertStealPercent     = "alerts.cpu_steal_percent"
	KeyCPUAlertStealMinutes     = "alerts.cpu_steal_minutes"
	KeyCPUAlertContainerPercent = "alerts.cpu_container_percent"
	KeyCPUAlertContainerMinutes = "alerts.cpu_container_minutes"
	KeyCPUAlertPlatformPercent  = "alerts.cpu_platform_percent"
	KeyCPUAlertPlatformMinutes  = "alerts.cpu_platform_minutes"
	KeyCPUAlertHysteresis       = "alerts.cpu_hysteresis_percent"
	KeyCPUAlertCooldownMinutes  = "alerts.cpu_cooldown_minutes"
)

func init() {
	// ref: 68b4d86c6bcb
	for _, d := range []struct {
		key, def, env, title, desc string
		lo, hi                     int
	}{
		{KeyCPUAlertHostPercent, "90", "APP_ALERT_CPU_HOST_PERCENT", "Host CPU alert percent", "Busy percent of all host cores that counts as sustained high CPU, from 1 to 100.", 1, 100},
		{KeyCPUAlertHostMinutes, "10", "APP_ALERT_CPU_HOST_MINUTES", "Host CPU alert minutes", "Minutes host CPU must stay high before the alert fires, and low before it recovers.", 1, 240},
		{KeyCPUAlertStealPercent, "10", "APP_ALERT_CPU_STEAL_PERCENT", "CPU steal alert percent", "Percent of CPU time taken by the hypervisor that counts as high steal, from 1 to 100.", 1, 100},
		{KeyCPUAlertStealMinutes, "10", "APP_ALERT_CPU_STEAL_MINUTES", "CPU steal alert minutes", "Minutes CPU steal must stay high before the alert fires, and low before it recovers.", 1, 240},
		{KeyCPUAlertContainerPercent, "90", "APP_ALERT_CPU_CONTAINER_PERCENT", "Container CPU alert percent", "Percent of one core an app's container must use to count as burning CPU; 200 means two cores.", 1, 25600},
		{KeyCPUAlertContainerMinutes, "15", "APP_ALERT_CPU_CONTAINER_MINUTES", "Container CPU alert minutes", "Minutes a container must stay busy before the alert fires, and quiet before it recovers.", 1, 240},
		{KeyCPUAlertPlatformPercent, "50", "APP_ALERT_CPU_PLATFORM_PERCENT", "Control plane and dockerd CPU alert percent", "Percent of one core the control plane or dockerd must use to count as burning CPU.", 1, 25600},
		{KeyCPUAlertPlatformMinutes, "10", "APP_ALERT_CPU_PLATFORM_MINUTES", "Control plane and dockerd CPU alert minutes", "Minutes the control plane or dockerd must stay busy before the alert fires.", 1, 240},
		{KeyCPUAlertHysteresis, "20", "APP_ALERT_CPU_HYSTERESIS_PERCENT", "CPU alert recovery margin", "A CPU alert recovers only below the threshold less this percent of it, so it does not flap.", 0, 90},
		{KeyCPUAlertCooldownMinutes, "30", "APP_ALERT_CPU_COOLDOWN_MINUTES", "CPU alert cooldown minutes", "Minutes after a CPU alert recovers before the same server or app can fire it again.", 0, 1440},
	} {
		Register(Definition{
			Key: d.key, Category: CategoryObservability, Kind: KindInt, Default: d.def, Env: d.env,
			Apply: ApplyLive, CheckValue: intRangeCheck(d.lo, d.hi), Title: d.title, Description: d.desc,
		})
	}
}
