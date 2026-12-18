import { useCallback, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { appResourceUsageQueryOptions } from '../../queries/appResourceUsage'
import type { AppResourceUsage } from '../../types/appResourceUsage'
import {
  PRESSURE_CRITICAL_PERCENT,
  PRESSURE_WARN_PERCENT,
} from '../nodes/pressureLevels'

export type UsageMode = 'off' | 'cpu' | 'memory'
export type UsageLevel = 'warn' | 'critical'

export const USAGE_MODE_KEY = 'levelrail-canvas-usage-layer'
// Telemetry samples land about every 15 s, so polling faster only repeats a reading.
export const USAGE_POLL_MS = Number(
  import.meta.env.VITE_CANVAS_USAGE_POLL_MS ?? 15000,
)

const MODES: readonly UsageMode[] = ['off', 'cpu', 'memory']

function readMode(): UsageMode {
  try {
    const raw = localStorage.getItem(USAGE_MODE_KEY)
    return MODES.find((m) => m === raw) ?? 'off'
  } catch {
    return 'off'
  }
}

export function usagePercent(
  row: AppResourceUsage,
  mode: Exclude<UsageMode, 'off'>,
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

// One batched request covers every app; it only runs while the layer is on and
// an app card is on screen, so offscreen-only views cost nothing.
export function useUsageLevels(
  mode: UsageMode,
  visibleApps: readonly string[],
): ReadonlyMap<string, UsageLevel> {
  const { data } = useQuery({
    ...appResourceUsageQueryOptions(),
    retry: false,
    enabled: mode !== 'off' && visibleApps.length > 0,
    refetchInterval: usagePollInterval,
  })
  return useMemo(() => {
    const out = new Map<string, UsageLevel>()
    if (mode === 'off' || !data) return out
    const wanted = new Set(visibleApps)
    for (const row of data) {
      if (!wanted.has(row.name)) continue
      const level = usageLevel(usagePercent(row, mode))
      if (level) out.set(row.name, level)
    }
    return out
  }, [data, mode, visibleApps])
}

// ref: 0ddaa30073de
