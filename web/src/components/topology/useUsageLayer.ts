import { useCallback, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { appResourceUsageQueryOptions } from '../../queries/appResourceUsage'
import { appsMetricsQueryOptions } from '../../queries/appsMetrics'
import { backupHealthQueryOptions } from '../../queries/backupProtection'
import { usageReportQueryOptions } from '../../queries/usage'
import { backupState } from '../../lib/canvasBackupState'
import type { AppResourceUsage } from '../../types/appResourceUsage'
import type { AppMetricsSummary } from '../../types/appsMetrics'
import type { ResourceHealth } from '../../types/backupProtection'
import type { UsageReport } from '../../types/usage'
import {
  PRESSURE_CRITICAL_PERCENT,
  PRESSURE_WARN_PERCENT,
} from '../nodes/pressureLevels'

export type UsageMode = 'off' | 'cpu' | 'memory' | 'cost' | 'errors' | 'backups'
export type UsageLevel = 'ok' | 'warn' | 'critical'

export const LEVEL_TONE = {
  ok: 'success',
  warn: 'warning',
  critical: 'danger',
} as const

// CPU and memory share one wording; the other lenses name what is wrong.
export function usageLevelKey(mode: UsageMode | undefined, level: UsageLevel) {
  return mode === 'cost' || mode === 'errors' || mode === 'backups'
    ? (`usage.lensLevel.${mode}.${level}` as const)
    : (`usage.level.${level === 'critical' ? 'critical' : 'warn'}` as const)
}

export const USAGE_MODE_KEY = 'levelrail-canvas-usage-layer'
// Telemetry samples land about every 15 s, so polling faster only repeats a reading.
export const USAGE_POLL_MS = Number(
  import.meta.env.VITE_CANVAS_USAGE_POLL_MS ?? 15000,
)

// Share of this month's total spend that one resource takes.
export const COST_WARN_SHARE_PERCENT = Number(
  import.meta.env.VITE_CANVAS_COST_WARN_SHARE_PERCENT ?? 10,
)
export const COST_CRITICAL_SHARE_PERCENT = Number(
  import.meta.env.VITE_CANVAS_COST_CRITICAL_SHARE_PERCENT ?? 25,
)
// Share of requests answered with a 5xx.
export const ERROR_WARN_PERCENT = Number(
  import.meta.env.VITE_CANVAS_ERROR_WARN_PERCENT ?? 1,
)
export const ERROR_CRITICAL_PERCENT = Number(
  import.meta.env.VITE_CANVAS_ERROR_CRITICAL_PERCENT ?? 5,
)

export const USAGE_MODES: readonly UsageMode[] = [
  'off',
  'cpu',
  'memory',
  'cost',
  'errors',
  'backups',
]

function readMode(): UsageMode {
  try {
    const raw = localStorage.getItem(USAGE_MODE_KEY)
    return USAGE_MODES.find((m) => m === raw) ?? 'off'
  } catch {
    return 'off'
  }
}

export function usagePercent(
  row: AppResourceUsage,
  mode: 'cpu' | 'memory',
): number | null {
  if (mode === 'cpu') return row.cpu_percent ?? null
  if (row.memory_usage_bytes === undefined || !row.memory_limit_bytes)
    return null
  return (row.memory_usage_bytes / row.memory_limit_bytes) * 100
}

export function usageLevel(percent: number | null): UsageLevel | null {
  if (percent === null) return null
  if (percent >= PRESSURE_CRITICAL_PERCENT) return 'critical'
  if (percent >= PRESSURE_WARN_PERCENT) return 'warn'
  return null
}

// One refetchInterval callback: false pauses polling while the tab is hidden.
export function usagePollInterval(): number | false {
  return document.visibilityState === 'visible' ? USAGE_POLL_MS : false
}

export function useUsageMode() {
  const [mode, setModeState] = useState<UsageMode>(readMode)
  const setMode = useCallback((next: UsageMode) => {
    setModeState(next)
    try {
      localStorage.setItem(USAGE_MODE_KEY, next)
    } catch {
      // Storage can be blocked; the layer still applies for this visit.
    }
  }, [])
  return { mode, setMode }
}

function step(
  percent: number,
  warn: number,
  critical: number,
): UsageLevel | null {
  if (percent >= critical) return 'critical'
  return percent >= warn ? 'warn' : null
}

export const cardKey = (kind: string, name: string) => `${kind}:${name}`

function costLevels(report: UsageReport): [string, UsageLevel | null][] {
  const total = report.totals.total
  if (!report.configured || total <= 0) return []
  return report.resources.map((r) => [
    cardKey(r.kind ?? '', r.name ?? ''),
    step(
      (r.total / total) * 100,
      COST_WARN_SHARE_PERCENT,
      COST_CRITICAL_SHARE_PERCENT,
    ),
  ])
}

function errorLevels(
  rows: readonly AppMetricsSummary[],
): [string, UsageLevel | null][] {
  return rows
    .filter((r) => r.has_traffic)
    .map((r) => [
      cardKey('app', r.name),
      step(r.error_rate_5xx * 100, ERROR_WARN_PERCENT, ERROR_CRITICAL_PERCENT),
    ])
}

function backupLevels(
  rows: readonly ResourceHealth[],
  nowMs: number,
): [string, UsageLevel][] {
  return rows
    .filter((r) => r.kind === 'database')
    .map((r) => {
      const { tone } = backupState(r, nowMs)
      return [
        cardKey('database', r.resource_name),
        tone === 'danger' ? 'critical' : tone === 'success' ? 'ok' : 'warn',
      ]
    })
}

// One batched request per lens, made only while it is on and a card it can
// tint is on screen. Cards with no data get no entry, so they stay neutral.
export function useUsageLevels(
  mode: UsageMode,
  visibleCards: readonly string[],
): ReadonlyMap<string, UsageLevel> {
  const on = (...modes: UsageMode[]) =>
    modes.includes(mode) && visibleCards.length > 0
  const usage = useQuery({
    ...appResourceUsageQueryOptions(),
    retry: false,
    enabled: on('cpu', 'memory'),
    refetchInterval: usagePollInterval,
  }).data
  const cost = useQuery({
    ...usageReportQueryOptions('mtd'),
    retry: false,
    enabled: on('cost'),
  }).data
  const metrics = useQuery({
    ...appsMetricsQueryOptions(),
    enabled: on('errors'),
  }).data
  const backups = useQuery({
    ...backupHealthQueryOptions(),
    retry: false,
    enabled: on('backups'),
  })
  return useMemo(() => {
    let found: [string, UsageLevel | null][] = []
    if ((mode === 'cpu' || mode === 'memory') && usage) {
      found = usage.map((r) => [
        cardKey('app', r.name),
        usageLevel(usagePercent(r, mode)),
      ])
    } else if (mode === 'cost' && cost) {
      found = costLevels(cost)
    } else if (mode === 'errors' && metrics) {
      found = errorLevels(metrics)
    } else if (mode === 'backups' && backups.data) {
      found = backupLevels(backups.data.resources, backups.dataUpdatedAt)
    }
    const wanted = new Set(visibleCards)
    const out = new Map<string, UsageLevel>()
    for (const [key, level] of found)
      if (level && wanted.has(key)) out.set(key, level)
    return out
  }, [
    mode,
    usage,
    cost,
    metrics,
    backups.data,
    backups.dataUpdatedAt,
    visibleCards,
  ])
}

// ref: 0ddaa30073de
