import type { ServiceMapEdge } from '../types/serviceMap'
import { appNodeId } from './canvasDraft'

// Build-time knobs: a rail is slow past warn and very slow past critical, so
// the pill reads at a glance next to the error share.
export const LATENCY_WARN_MS = Number(
  import.meta.env.VITE_CANVAS_LATENCY_WARN_MS ?? 500,
)
export const LATENCY_CRITICAL_MS = Number(
  import.meta.env.VITE_CANVAS_LATENCY_CRITICAL_MS ?? 2000,
)

export type LatencyLevel = 'ok' | 'warn' | 'critical'

export interface EdgeLatency {
  // Median; absent when an older server does not send it.
  p50Ms?: number
  p95Ms: number
  // Whole percent of calls that failed; 0 when none did.
  errorPercent: number
  level: LatencyLevel
}

export function latencyLevel(p95Ms: number): LatencyLevel {
  if (p95Ms >= LATENCY_CRITICAL_MS) return 'critical'
  if (p95Ms >= LATENCY_WARN_MS) return 'warn'
  return 'ok'
}

// Keyed by canvas node ids "from>to"; edges with no calls or no p95 are left out.
export function edgeLatencyMap(
  edges: readonly ServiceMapEdge[],
): Map<string, EdgeLatency> {
  const out = new Map<string, EdgeLatency>()
  for (const e of edges) {
    if (e.calls <= 0 || !(e.p95_ms > 0)) continue
    out.set(`${appNodeId(e.from)}>${appNodeId(e.to)}`, {
      ...(e.p50_ms && e.p50_ms > 0 ? { p50Ms: Math.round(e.p50_ms) } : {}),
      p95Ms: Math.round(e.p95_ms),
      errorPercent: Math.round(e.error_share * 100),
      level: latencyLevel(e.p95_ms),
    })
  }
  return out
}

// ref: 2267ae367361
