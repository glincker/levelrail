import type { ChartRow } from './metricChart'
import type { GrowthSeries } from '../queries/databaseGrowth'

export interface GrowthMover {
  key: string
  schema: string
  table: string
  latest: number
  delta: number
}

// Totals per sample time: tables on the primary line, indexes on the secondary.
export function growthRows(series: readonly GrowthSeries[]): ChartRow[] {
  const byTime = new Map<number, ChartRow>()
  for (const s of series) {
    for (const p of s.points) {
      const t = Date.parse(p.at)
      if (Number.isNaN(t)) continue
      const row = byTime.get(t) ?? { t, primary: 0, secondary: 0 }
      if (s.index) row.secondary = (row.secondary ?? 0) + p.bytes
      else row.primary = (row.primary ?? 0) + p.bytes
      byTime.set(t, row)
    }
  }
  return [...byTime.values()].sort((a, b) => a.t - b.t)
}

// Tables ordered by how much they grew over the window, largest change first.
export function growthMovers(
  series: readonly GrowthSeries[],
  limit: number,
): GrowthMover[] {
  const movers: GrowthMover[] = []
  for (const s of series) {
    const first = s.points[0]
    const last = s.points[s.points.length - 1]
    if (s.index || !first || !last) continue
    movers.push({
      key: `${s.schema}.${s.table}`,
      schema: s.schema,
      table: s.table,
      latest: last.bytes,
      delta: last.bytes - first.bytes,
    })
  }
  return movers
    .sort(
      (a, b) => Math.abs(b.delta) - Math.abs(a.delta) || b.latest - a.latest,
    )
    .slice(0, limit)
}
