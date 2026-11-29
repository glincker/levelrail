// Same-key queries mounted by several components in one page load would each
// refetch at staleTime 0; this window collapses them to a single request.
export const DEDUPE_STALE_MS = 10_000

// Keeps the last dashboard counts across a long idle so the return paints them at once while a refetch runs.
export const DASHBOARD_GC_MS = 30 * 60_000
