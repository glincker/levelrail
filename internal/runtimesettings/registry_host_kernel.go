package runtimesettings

// KeyHostKernelWindow is how far back kernel faults are reported.
const KeyHostKernelWindow = "host.kernel_event_window"

func init() {
	// ref: b83795267115
	Register(Definition{
		Key: KeyHostKernelWindow, Category: CategoryObservability, Kind: KindDuration, Default: "24h",
		Env: "APP_HOST_KERNEL_EVENT_WINDOW", Apply: ApplyLive,
		Title:       "Kernel fault window",
		Description: "OOM kills, disk errors and read-only remounts found in the kernel log this far back are reported on the server and in the attention feed.",
	})
}
