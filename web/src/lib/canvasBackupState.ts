import { nextRuns, parseCron } from './cronNext'
import type { Tone } from '@/components/kit/tone'
import type { ResourceHealth } from '../types/backupProtection'

const MINUTE_MS = 60_000
const HOUR_MS = 60 * MINUTE_MS
const DAY_MS = 24 * HOUR_MS

export interface BackupState {
  tone: Tone
  kind: 'none' | 'failed' | 'ok'
  at?: string
}

// The gap between two scheduled runs is the staleness limit, so nothing is hardcoded.
export function scheduleIntervalMs(
  schedule: string | undefined,
  nowMs: number,
): number | null {
  const spec = schedule ? parseCron(schedule) : null
  if (!spec) return null
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
  const [a, b] = nextRuns(spec, tz, nowMs, 2)
  return a !== undefined && b !== undefined ? b - a : null
}

export function backupState(
  health: ResourceHealth | undefined,
  nowMs: number,
): BackupState {
  const last = health?.last_backup
  if (!health || !last) {
    return { tone: 'warning', kind: 'none' }
  }
  if (health.last_attempt?.status === 'failed' || health.state === 'failing') {
    return { tone: 'danger', kind: 'failed', at: health.last_attempt?.at }
  }
  const interval = scheduleIntervalMs(health.schedule, nowMs)
  const stale = interval !== null && nowMs - Date.parse(last.at) > interval
  return { tone: stale ? 'warning' : 'success', kind: 'ok', at: last.at }
}

export function ageParts(ms: number): { value: number; unit: string } {
  if (ms >= DAY_MS) return { value: Math.floor(ms / DAY_MS), unit: 'day' }
  if (ms >= HOUR_MS) return { value: Math.floor(ms / HOUR_MS), unit: 'hour' }
  return { value: Math.max(1, Math.floor(ms / MINUTE_MS)), unit: 'minute' }
}

// ref: 8741ef99fd21
