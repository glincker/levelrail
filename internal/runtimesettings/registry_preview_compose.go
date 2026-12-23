package runtimesettings

// Keys capping what one compose pull request preview may ask for.
const (
	KeyPreviewComposeMaxServices  = "preview.compose_max_services"
	KeyPreviewComposeMaxMemoryMiB = "preview.compose_max_memory_mib"
	KeyPreviewComposeMaxCPUMillis = "preview.compose_max_cpu_millis"
)

func init() {
	// ref: 3eb17c73a87c
	registerLimit(Definition{
		Key: KeyPreviewComposeMaxServices, Category: CategoryDeploys, Default: "10", Env: "APP_PREVIEW_COMPOSE_MAX_SERVICES", Apply: ApplyLive,
		Title:       "Compose preview: max services",
		Description: "Most services one pull request preview of a compose app may start, from 1 to 100. A larger file fails the preview.",
	}, 1, 100)
	registerLimit(Definition{
		Key: KeyPreviewComposeMaxMemoryMiB, Category: CategoryDeploys, Default: "4096", Env: "APP_PREVIEW_COMPOSE_MAX_MEMORY_MIB", Apply: ApplyLive,
		Title:       "Compose preview: max total memory (MiB)",
		Description: "Memory limits of all services in one compose preview added together, from 64 to 1048576 MiB.",
	}, 64, 1048576)
	registerLimit(Definition{
		Key: KeyPreviewComposeMaxCPUMillis, Category: CategoryDeploys, Default: "4000", Env: "APP_PREVIEW_COMPOSE_MAX_CPU_MILLIS", Apply: ApplyLive,
		Title:       "Compose preview: max total CPU (millicores)",
		Description: "CPU limits of all services in one compose preview added together, from 100 to 256000 millicores (1000 is one core).",
	}, 100, 256000)
}
