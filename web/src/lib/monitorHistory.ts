import type { MonitorResult, MonitorResults } from '../types/monitor'

export function newestFirst(results?: MonitorResults): MonitorResult[] {
  return [...(results?.raw ?? [])].sort((a, b) => b.at - a.at)
}

export function recentStats(rows: MonitorResult[]): {
  failed: number
  avgLatency: number | undefined
} {
  // Failed probes report a timeout or zero, which would skew the average.
  const ok = rows.filter((r) => r.ok)
  return {
    failed: rows.length - ok.length,
    avgLatency:
      ok.length === 0
        ? undefined
        : Math.round(ok.reduce((n, r) => n + r.latency_ms, 0) / ok.length),
  }
}

// ref: 7ac8b80f5490
