// Turns the readings a chart shows into an alert limit, or says why it cannot.

// Every default of the suggestion, each overridable at build time.
export const THRESHOLD_SUGGESTION = {
  headroomPercent: Number(
    import.meta.env.VITE_ALERT_SUGGEST_HEADROOM_PERCENT ?? 20,
  ),
  minPoints: Number(import.meta.env.VITE_ALERT_SUGGEST_MIN_POINTS ?? 30),
  minRangeMs: Number(
    import.meta.env.VITE_ALERT_SUGGEST_MIN_RANGE_MS ?? 3_600_000,
  ),
  memoryCapPercent: Number(
    import.meta.env.VITE_ALERT_SUGGEST_MEMORY_CAP_PERCENT ?? 95,
  ),
  forDuration: String(import.meta.env.VITE_ALERT_SUGGEST_FOR_DURATION ?? '5m'),
}

export type ChartAlertMetric = 'cpu_percent' | 'memory_usage_bytes'

// Size of one entered unit in the rule's unit: percent stays, memory is typed in MiB.
export const ALERT_UNIT_SIZE: Record<ChartAlertMetric, number> = {
  cpu_percent: 1,
  memory_usage_bytes: 1024 * 1024,
}

export interface SamplePoint {
  value: number
  /** Largest raw sample of the bucket; the rule compares raw samples. */
  max?: number
}

const peak = (p: SamplePoint) => p.max ?? p.value

export type NoSuggestionReason = 'noData' | 'shortRange' | 'fewPoints' | 'zero'

export type ThresholdSuggestion =
  | { reason: NoSuggestionReason; count: number }
  | {
      reason: null
      highest: number
      /** In entered units (percent or MiB). */
      limit: number
      /** Set when the memory limit held the suggestion down. */
      memoryLimit?: number
    }

// Two significant digits, always upward.
function roundUp(value: number): number {
  const step = 10 ** (Math.floor(Math.log10(value)) - 1)
  return Number((Math.ceil(value / step - 1e-9) * step).toPrecision(12))
}

export function suggestThreshold(input: {
  metric: ChartAlertMetric
  points: readonly SamplePoint[]
  rangeMs: number
  memoryLimit?: number
}): ThresholdSuggestion {
  const values = input.points.map(peak).filter(Number.isFinite)
  const count = values.length
  if (count === 0) return { reason: 'noData', count }
  const highest = values.reduce((a, b) => Math.max(a, b))
  if (highest <= 0) return { reason: 'zero', count }
  if (input.rangeMs < THRESHOLD_SUGGESTION.minRangeMs)
    return { reason: 'shortRange', count }
  if (count < THRESHOLD_SUGGESTION.minPoints)
    return { reason: 'fewPoints', count }

  const size = ALERT_UNIT_SIZE[input.metric]
  const limit = roundUp(
    (highest * (1 + THRESHOLD_SUGGESTION.headroomPercent / 100)) / size,
  )
  if (input.metric === 'memory_usage_bytes' && input.memoryLimit) {
    const cap = Math.floor(
      (input.memoryLimit * THRESHOLD_SUGGESTION.memoryCapPercent) / 100 / size,
    )
    if (cap > 0 && limit > cap) {
      return {
        reason: null,
        highest,
        limit: cap,
        memoryLimit: input.memoryLimit,
      }
    }
  }
  return { reason: null, highest, limit }
}

/** How many separate times the readings went above the limit. */
export function countCrossings(
  points: readonly SamplePoint[],
  limit: number,
): number {
  let crossings = 0
  let above = false
  for (const point of points) {
    const next = peak(point) > limit
    if (next && !above) crossings += 1
    above = next
  }
  return crossings
}

// ref: 0ec221d7d271
