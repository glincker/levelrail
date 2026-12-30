function envNumber(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

// Room above the peak, so the busiest normal moment does not page anyone.
const HEADROOM_PERCENT = envNumber(
  import.meta.env.VITE_ALERT_SUGGEST_HEADROOM_PERCENT,
  25,
)
const MIN_HISTORY_HOURS = envNumber(
  import.meta.env.VITE_ALERT_SUGGEST_MIN_HISTORY_HOURS,
  24,
)

function roundUp(value: number): number {
  const step = 10 ** (Math.floor(Math.log10(value)) - 1)
  return Number((Math.ceil(value / step) * step).toPrecision(12))
}

export interface UsageStats {
  usual: number
  peak: number
  suggested: number
}

/** null when the readings cover too little time to say what is normal. */
export function usageStats(
  points: readonly { timestamp: string; value: number }[],
): UsageStats | null {
  const times = points
    .map((p) => Date.parse(p.timestamp))
    .filter((t) => !Number.isNaN(t))
  if (times.length < 2) return null
  const hours = (Math.max(...times) - Math.min(...times)) / 3_600_000
  if (hours < MIN_HISTORY_HOURS) return null
  const values = points.map((p) => p.value).sort((a, b) => a - b)
  const peak = values[values.length - 1] ?? 0
  if (peak <= 0) return null
  return {
    usual: values[Math.floor(values.length / 2)] ?? 0,
    peak,
    suggested: roundUp(peak * (1 + HEADROOM_PERCENT / 100)),
  }
}

// ref: 22b0bdf3f412
