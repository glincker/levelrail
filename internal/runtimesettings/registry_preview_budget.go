package runtimesettings

// Keys capping what all pull request previews together may reserve.
const (
	KeyPreviewBudgetMemoryMiB = "preview.budget_memory_mib"
	KeyPreviewBudgetCPUMillis = "preview.budget_cpu_millis"
)

func init() {
	// ref: b25037bfbc96
	registerLimit(Definition{
		Key: KeyPreviewBudgetMemoryMiB, Category: CategoryDeploys, Default: "0", Env: "APP_PREVIEW_BUDGET_MEMORY_MIB", Apply: ApplyLive,
		Title:       "Previews: total memory budget (MiB)",
		Description: "Memory all previews together may reserve, from 0 to 4194304 MiB; 0 means no budget. A new preview that does not fit is held with a reason. Running previews are never stopped or removed for it.",
	}, 0, 4194304)
	registerLimit(Definition{
		Key: KeyPreviewBudgetCPUMillis, Category: CategoryDeploys, Default: "0", Env: "APP_PREVIEW_BUDGET_CPU_MILLIS", Apply: ApplyLive,
		Title:       "Previews: total CPU budget (millicores)",
		Description: "CPU all previews together may reserve, from 0 to 1024000 millicores (1000 is one core); 0 means no budget. A new preview that does not fit is held with a reason. Running previews are never stopped or removed for it.",
	}, 0, 1024000)
}
