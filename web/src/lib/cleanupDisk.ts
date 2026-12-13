import type { RuntimeSetting } from '../types/runtimeSettings'
import type { CleanupMode, CleanupTarget } from '../types/cleanup'
import { isReadThrough } from './cleanup'

export const CLEANUP_AUTO_KEY = 'cleanup.auto'
export const CLEANUP_LOW_DISK_KEY = 'cleanup.low_disk_percent'
export const CLEANUP_TARGET_FREE_KEY = 'cleanup.target_free_percent'
export const CLEANUP_SETTING_KEYS = [
  CLEANUP_AUTO_KEY,
  CLEANUP_LOW_DISK_KEY,
  CLEANUP_TARGET_FREE_KEY,
] as const

function envPercent(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 && n < 100 ? n : fallback
}

// Shares the free-space default with the disk banner so both agree before a server value exists.
export const DEFAULT_LOW_DISK_PERCENT = envPercent(
  import.meta.env.VITE_DISK_WARN_FREE_PERCENT,
  10,
)
export const DEFAULT_TARGET_FREE_PERCENT = envPercent(
  import.meta.env.VITE_DISK_TARGET_FREE_PERCENT,
  20,
)
const SOON_MARGIN_PERCENT = envPercent(
  import.meta.env.VITE_DISK_SOON_MARGIN_PERCENT,
  5,
)

export type CleanupDiskState = 'healthy' | 'soon' | 'over'

export const DISK_STATE_TONE: Record<
  CleanupDiskState,
  'success' | 'warning' | 'danger'
> = {
  healthy: 'success',
  soon: 'warning',
  over: 'danger',
}

export interface CleanupDisk {
  state: CleanupDiskState
  usedBytes: number
  freeBytes: number
  totalBytes: number
  usedPercent: number
  /** Used percent at which cleanup starts, so the bar can mark it. */
  thresholdUsedPercent: number
}

/** The threshold is a free-space percent: cleanup starts once free space drops under it. */
export function assessCleanupDisk(
  totalBytes: number | undefined,
  freeBytes: number | undefined,
  lowFreePercent = DEFAULT_LOW_DISK_PERCENT,
  soonMargin = SOON_MARGIN_PERCENT,
): CleanupDisk | undefined {
  if (!totalBytes || freeBytes === undefined) return undefined
  const free = Math.min(Math.max(freeBytes, 0), totalBytes)
  const freePercent = (free / totalBytes) * 100
  let state: CleanupDiskState = 'healthy'
  if (freePercent < lowFreePercent) state = 'over'
  else if (freePercent < lowFreePercent + soonMargin) state = 'soon'
  return {
    state,
    totalBytes,
    freeBytes: free,
    usedBytes: totalBytes - free,
    usedPercent: 100 - freePercent,
    thresholdUsedPercent: 100 - lowFreePercent,
  }
}

export function settingOf(
  settings: RuntimeSetting[] | undefined,
  key: string,
): RuntimeSetting | undefined {
  return settings?.find((s) => s.key === key)
}

export function percentSetting(
  settings: RuntimeSetting[] | undefined,
  key: string,
  fallback: number,
): number {
  const n = Number(settingOf(settings, key)?.value)
  return Number.isFinite(n) && n > 0 && n < 100 ? n : fallback
}

export function autoSetting(settings: RuntimeSetting[] | undefined): boolean {
  const v = settingOf(settings, CLEANUP_AUTO_KEY)?.value
  return v === true || v === 'true'
}

export type ModeBadge = 'auto' | 'preview' | 'manual'

/** Preview wins so a half-reviewed category never reads as fully automatic. */
export function modeBadgeOf(targets: CleanupTarget[]): ModeBadge {
  const managed = targets.filter((t) => !isReadThrough(t))
  if (managed.some((t) => t.mode === 'preview')) return 'preview'
  if (managed.length > 0 && managed.every((t) => t.mode === 'on')) return 'auto'
  return 'manual'
}

export function badgeForMode(mode: CleanupMode): ModeBadge {
  if (mode === 'on') return 'auto'
  return mode === 'preview' ? 'preview' : 'manual'
}

/** Sum of the server's reclaimable figure; null until at least one target reports it. */
export function reclaimableBytes(targets: CleanupTarget[]): number | null {
  const known = targets.filter((t) => typeof t.reclaimable_bytes === 'number')
  if (known.length === 0) return null
  return known.reduce((sum, t) => sum + (t.reclaimable_bytes ?? 0), 0)
}

/** Free percent must stay above the trigger or cleanup would stop before it started. */
export function validPercents(low: number, target: number): boolean {
  return (
    Number.isInteger(low) &&
    Number.isInteger(target) &&
    low >= 1 &&
    low <= 90 &&
    target > low &&
    target <= 95
  )
}

// ref: 6ea40f8b868a
