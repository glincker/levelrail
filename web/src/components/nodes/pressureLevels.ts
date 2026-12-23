import type { NodeResourceUsage } from '../../types/fleetResourceUsage'

// Same 80 and 90 steps the capacity guardrails use; 90 is also the server's
// default disk alert level. Env can retune them without a rebuild of the logic.
export const PRESSURE_WARN_PERCENT = Number(
  import.meta.env.VITE_NODE_PRESSURE_WARN_PERCENT ?? 80,
)
export const PRESSURE_CRITICAL_PERCENT = Number(
  import.meta.env.VITE_NODE_PRESSURE_CRITICAL_PERCENT ?? 90,
)
// Four missed 15 s agent heartbeats: past this the agent is likely gone.
export const HEARTBEAT_STALE_SECONDS = Number(
  import.meta.env.VITE_NODE_HEARTBEAT_STALE_SECONDS ?? 60,
)

export type PressureLevel = 'ok' | 'warn' | 'critical'

export function pressureLevel(percent: number): PressureLevel {
  if (percent >= PRESSURE_CRITICAL_PERCENT) return 'critical'
  if (percent >= PRESSURE_WARN_PERCENT) return 'warn'
  return 'ok'
}

export function heartbeatAgeSeconds(
  lastSeen: string | undefined,
  nowMs: number,
): number | null {
  if (!lastSeen) return null
  const then = new Date(lastSeen).getTime()
  if (Number.isNaN(then)) return null
  return Math.max(0, Math.floor((nowMs - then) / 1000))
}

export function isHeartbeatStale(ageSeconds: number | null): boolean {
  return ageSeconds === null || ageSeconds > HEARTBEAT_STALE_SECONDS
}

export function diskPercent(usage?: NodeResourceUsage): number | null {
  if (!usage?.disk_total_bytes || usage.disk_used_bytes === undefined) {
    return null
  }
  return (usage.disk_used_bytes / usage.disk_total_bytes) * 100
}

export function memoryPercent(usage?: NodeResourceUsage): number | null {
  if (!usage?.memory_total_bytes) return null
  const used =
    usage.memory_available_bytes !== undefined
      ? usage.memory_total_bytes - usage.memory_available_bytes
      : usage.memory_usage_bytes
  if (used === undefined) return null
  return (used / usage.memory_total_bytes) * 100
}

// ref: 12b7b4281182

// Sub 1% values keep a decimal so a real load never reads as 0%.
export function formatPercent(percent: number): string {
  return percent > 0 && percent < 1
    ? `${percent.toFixed(1)}%`
    : `${Math.round(percent)}%`
}
