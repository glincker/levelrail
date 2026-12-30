// Shared formatting, series-merging, and marker types for recharts-based
// metric line charts. MetricsDashboard.tsx (per-app) and
// NodeMetricsDashboard.tsx (per-node) both render the same kind of
// small-multiple line chart against a real, live-refreshing time
// series, so the presentational pieces (byte/percent formatting, axis
// tick formatting, merging a primary+secondary series into one row set)
// live here once rather than being copy-pasted a second time when the
// node dashboard was added: exactly the kind of duplication SonarCloud
// has flagged in this codebase before. Data-fetching stays out of this
// file on purpose: the two dashboards query different endpoints
// (queries/metrics.ts vs queries/nodeMetrics.ts) with different cache
// keys, so each owns its own useQuery call and only hands the resolved
// series in here.

import { useMemo } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import type { MetricSeries } from '../types/metrics'
import { formatCpuPercent } from './cpuAlerts'
import { formatDate, formatTime } from './formatDate'

export type ChartUnit =
  'percent' | 'cpu' | 'bytes' | 'count' | 'seconds' | 'rate' | 'ms'

export interface ChartRow {
  t: number
  primary?: number
  secondary?: number
  tertiary?: number
  /** Same series one period earlier, shifted onto this row's time. */
  previous?: number
}

// A single vertical marker line on a chart, e.g. one deploy attempt on
// the per-app dashboard. Deliberately not shaped around DeployAttempt:
// NodeMetricsDashboard has no per-node deploy history to plot (deploys
// are an app-scoped concept, internal/api/deploy_attempts.go), so it
// simply never produces any markers, rather than this shared chart
// needing to know what a "deploy" is.
export interface ChartMarker {
  key: string
  t: number
  color: string
  tooltip: string
  /** What the marker stands for; drives the click behaviour. */
  kind?: 'deploy' | 'restart' | 'note'
}

// Deliberately not lib/format.ts's formatBytes: that formatter treats 0
// (and negative) as "not set", the right call for an optional resource
// config field (AppOverview's memory limit), but wrong here, where 0
// bytes in a time bucket is a real, meaningful data point, not an
// absent one.
export function formatByteValue(value: number): string {
  if (!Number.isFinite(value)) {
    return '-'
  }
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let v = Math.abs(value)
  let unitIndex = 0
  while (v >= 1024 && unitIndex < units.length - 1) {
    v /= 1024
    unitIndex += 1
  }
  const sign = value < 0 ? '-' : ''
  const decimals = unitIndex > 0 && v < 10 ? 1 : 0
  return `${sign}${v.toFixed(decimals)} ${units[unitIndex]}`
}

// formatDurationValue renders a seconds figure the way an operator
// scanning a build-duration chart actually reads it: whole seconds
// under a minute (build times under 60s are common and a decimal
// second is noise), minutes+seconds up to an hour, and hours+minutes
// beyond that. Never negative in practice (a real build duration), but
// falls back to a plain second figure rather than crashing if it ever
// is.
export function formatDurationValue(value: number): string {
  if (!Number.isFinite(value)) {
    return '-'
  }
  const totalSeconds = Math.round(Math.abs(value))
  const sign = value < 0 ? '-' : ''
  if (totalSeconds < 60) {
    return `${sign}${totalSeconds}s`
  }
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  if (hours > 0) {
    return `${sign}${hours}h ${minutes}m`
  }
  return `${sign}${minutes}m ${seconds}s`
}

export function formatMetricValue(unit: ChartUnit, value: number): string {
  switch (unit) {
    case 'percent':
      return `${value.toFixed(1)}%`
    case 'cpu':
      return formatCpuPercent(value)
    case 'bytes':
      return formatByteValue(value)
    case 'seconds':
      return formatDurationValue(value)
    case 'count':
      return Number.isFinite(value) ? value.toFixed(0) : '-'
    case 'rate':
      return Number.isFinite(value)
        ? `${value.toFixed(value < 10 ? 2 : 0)}/s`
        : '-'
    case 'ms':
      return Number.isFinite(value)
        ? `${value.toFixed(value < 10 ? 1 : 0)} ms`
        : '-'
    default:
      return String(value)
  }
}

export function formatAxisTick(ms: number, spanMs: number): string {
  const date = new Date(ms)
  // Longer than ~36h: bare hour:minute stops being enough to tell points
  // apart across days, so a short date prefix is added.
  if (spanMs > 36 * 60 * 60 * 1000) {
    return formatDate(date, {
      month: 'short',
      day: 'numeric',
    })
  }
  return formatTime(date, {
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function mergeMetricSeries(
  primary: MetricSeries | undefined,
  secondary: MetricSeries | undefined,
): ChartRow[] {
  const rows = new Map<number, ChartRow>()
  for (const point of primary?.points ?? []) {
    const t = Date.parse(point.timestamp)
    if (Number.isNaN(t)) {
      continue
    }
    rows.set(t, { ...rows.get(t), t, primary: point.value })
  }
  for (const point of secondary?.points ?? []) {
    const t = Date.parse(point.timestamp)
    if (Number.isNaN(t)) {
      continue
    }
    rows.set(t, { ...rows.get(t), t, secondary: point.value })
  }
  return Array.from(rows.values()).sort((a, b) => a.t - b.t)
}

// A sleeping app reports nothing, which reads as a gap. Draw it as zero from
// the moment it slept so the chart shows idle, not missing data.
export function zeroFillSleep(
  rows: ChartRow[],
  sleepSince: number | undefined,
  from: number,
  to: number,
  keys: ReadonlyArray<'primary' | 'secondary'>,
): ChartRow[] {
  if (sleepSince === undefined || sleepSince >= to) {
    return rows
  }
  const start = Math.max(sleepSince, from)
  const zero = (t: number): ChartRow => {
    const row: ChartRow = { t }
    for (const k of keys) {
      row[k] = 0
    }
    return row
  }
  const kept = rows.filter((r) => r.t < start)
  return [...kept, zero(start), zero(to)]
}

// The most recent primary-series value, formatted, shown next to a
// chart's title as a "current reading" the way Vercel/Grafana
// small-multiple panels pair a stat with a sparkline rather than making
// the reader trace the line to the right edge to find "now".
export function latestReading(
  rows: ChartRow[],
  unit: ChartUnit,
): string | null {
  for (let i = rows.length - 1; i >= 0; i -= 1) {
    const value = rows[i]?.primary
    if (value !== undefined) {
      return formatMetricValue(unit, value)
    }
  }
  return null
}

// A text alternative for the recharts SVG, which has no accessible
// content of its own: read by role="img"'s aria-label on the chart's
// wrapping element (MetricChartCard) instead of leaving a screen reader
// with nothing but silent tick-label text nodes.
export function chartAccessibleSummary(
  rows: ChartRow[],
  unit: ChartUnit,
  title: string,
): string {
  const values = rows
    .map((row) => row.primary)
    .filter((value): value is number => value !== undefined)
  if (values.length === 0) {
    return `${title} chart, no data in this range.`
  }
  const min = Math.min(...values)
  const max = Math.max(...values)
  const current = values[values.length - 1] as number
  return `${title} chart. Current ${formatMetricValue(unit, current)}, ranging from ${formatMetricValue(unit, min)} to ${formatMetricValue(unit, max)} over ${values.length} data points.`
}

export interface MergedChartQuery {
  rows: ChartRow[]
  isLoading: boolean
  error: Error | null
}

// The primary/secondary query-merging block shared by MetricsDashboard.tsx's
// ChartCard and NodeMetricsDashboard.tsx's NodeChartCard: both call two
// query hooks unconditionally (rules of hooks: `hasSecondary` gates via
// `enabled` on the query itself, not a conditional hook call, the same
// pattern both callers' own comments explain), then derive isLoading,
// error, and the merged rows from them identically, differing only in
// which query hook produced primaryQuery/secondaryQuery in the first
// place (useMetricSeries vs useNodeMetricSeries). NodeMetricSeries is
// structurally compatible with MetricSeries here (same `points` shape,
// see types/nodeMetrics.ts), the same reasoning mergeMetricSeries above
// already relies on.
export function useMergedChartQuery(
  primaryQuery: UseQueryResult<MetricSeries, Error>,
  secondaryQuery: UseQueryResult<MetricSeries, Error>,
  hasSecondary: boolean,
): MergedChartQuery {
  const isLoading =
    primaryQuery.isLoading || (hasSecondary && secondaryQuery.isLoading)
  const error =
    primaryQuery.error ?? (hasSecondary ? secondaryQuery.error : null)

  const rows = useMemo(
    () =>
      mergeMetricSeries(
        primaryQuery.data,
        hasSecondary ? secondaryQuery.data : undefined,
      ),
    [primaryQuery.data, secondaryQuery.data, hasSecondary],
  )

  return { rows, isLoading, error }
}
