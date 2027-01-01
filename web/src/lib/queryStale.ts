// Same-key queries mounted by several components in one page load would each
// refetch at staleTime 0; this window collapses them to a single request.
export const DEDUPE_STALE_MS = 10_000

// Org, team, role and registry lists change on an explicit edit that invalidates them, so a page revisit inside this window skips the refetch.
export const SLOW_STALE_MS = envMs(
  import.meta.env.VITE_QUERY_SLOW_STALE_MS as string | undefined,
  60_000,
)

// Catalogs compiled into the server only change with an upgrade.
export const CATALOG_STALE_MS = 5 * 60_000

// Keeps the last dashboard counts across a long idle so the return paints them at once while a refetch runs.
export const DASHBOARD_GC_MS = 30 * 60_000

// Client-wide defaults. A page that mounts a key again inside this window reuses the cache instead of refetching.
export const DEFAULT_STALE_MS = envMs(
  import.meta.env.VITE_QUERY_STALE_MS as string | undefined,
  10_000,
)

// Five minutes of unused cache keeps back-navigation instant without holding old pages for hours.
export const DEFAULT_GC_MS = envMs(
  import.meta.env.VITE_QUERY_GC_MS as string | undefined,
  5 * 60_000,
)

// An empty, negative or non numeric override falls back to the default instead of disabling the cache.
function envMs(raw: string | undefined, fallback: number): number {
  if (raw === undefined || raw.trim() === '') return fallback
  const n = Number(raw)
  return Number.isFinite(n) && n >= 0 ? n : fallback
}

// ref: 3303652727ec
