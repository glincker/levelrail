import type { ChartMarker, ChartRow } from './metricChart'

// Fewer readings than this on a side says nothing about the deploy.
const MIN_SAMPLES = 3
const WINDOW_SHARE = 20
const MIN_WINDOW_MS = 10 * 60_000

export interface DeployDelta {
  before: number
  after: number
  /** Percent change, undefined when the before value is zero. */
  change?: number
}

function mean(rows: readonly ChartRow[], from: number, to: number) {
  const values = rows.flatMap((r) =>
    r.t >= from && r.t < to && r.primary !== undefined ? [r.primary] : [],
  )
  if (values.length < MIN_SAMPLES) return undefined
  return values.reduce((a, b) => a + b, 0) / values.length
}

/** annotateDeployMarkers adds the before and after average to each deploy marker's tooltip. */
export function annotateDeployMarkers(
  markers: ChartMarker[],
  rows: readonly ChartRow[],
  rangeMs: number,
  describe: (delta: DeployDelta) => string,
): ChartMarker[] {
  const window = Math.max(MIN_WINDOW_MS, rangeMs / WINDOW_SHARE)
  const deploys = markers.filter((m) => m.kind === 'deploy').map((m) => m.t)
  return markers.map((m) => {
    if (m.kind !== 'deploy') return m
    // Stop at the neighbouring deploys so a change is not blamed on the wrong one.
    const prev = Math.max(m.t - window, ...deploys.filter((t) => t < m.t))
    const next = Math.min(m.t + window, ...deploys.filter((t) => t > m.t))
    const before = mean(rows, prev, m.t)
    const after = mean(rows, m.t, next)
    if (before === undefined || after === undefined) return m
    const change =
      before === 0 ? undefined : Math.round(((after - before) / before) * 100)
    return {
      ...m,
      tooltip: `${m.tooltip}. ${describe({ before, after, change })}`,
    }
  })
}

// ref: c5d8c63376e0
