import { useSyncExternalStore } from 'react'

// Freshness of the latest hub read, taken from the additive meta block or the cache headers.
export interface CfFreshness {
  // Epoch ms the data was last known good, or null when the read carried no hint.
  at: number | null
  degraded: boolean
  retryAfterSec: number | null
}

interface ReadBody {
  meta?: { checked_at?: string } | null
  sources?: { cloudflare?: string } | null
}

const IDLE: CfFreshness = { at: null, degraded: false, retryAfterSec: null }
let current: CfFreshness = IDLE
const listeners = new Set<() => void>()

function num(raw: string | null): number | null {
  if (raw === null || raw.trim() === '') return null
  const n = Number(raw)
  return Number.isFinite(n) && n >= 0 ? n : null
}

// Meta wins over the age header; the header covers bare arrays and bodies with their own meta.
export function readFreshness(
  body: unknown,
  headers: Headers,
  now: number = Date.now(),
): CfFreshness {
  const b = (body && typeof body === 'object' ? body : {}) as ReadBody
  const checked = b.meta?.checked_at ? Date.parse(b.meta.checked_at) : NaN
  const age = num(headers.get('X-Levelrail-Age'))
  let at: number | null = null
  if (!Number.isNaN(checked)) at = checked
  else if (age !== null) at = now - age * 1000
  return {
    at,
    degraded: b.sources?.cloudflare === 'unavailable',
    retryAfterSec: num(headers.get('Retry-After')),
  }
}

export function recordCfRead(body: unknown, headers: Headers): void {
  current = readFreshness(body, headers)
  for (const l of listeners) l()
}

// The hub timestamp: meta, then header (both folded into `at`), then the query's own update time.
export function pickUpdatedAt(
  f: CfFreshness,
  dataUpdatedAt: number,
): number | null {
  return f.at ?? (dataUpdatedAt || null)
}

function subscribe(cb: () => void) {
  listeners.add(cb)
  return () => {
    listeners.delete(cb)
  }
}

export function useCfFreshness(): CfFreshness {
  return useSyncExternalStore(
    subscribe,
    () => current,
    () => IDLE,
  )
}
