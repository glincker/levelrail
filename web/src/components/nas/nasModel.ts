import type { StatusState } from '../kit/tone'
import type { Tone } from '../kit/tone'
import type { NasHealth } from '../../queries/nas'

export type NasLevel = 'ok' | 'unknown' | 'warning' | 'critical'

// Anything unrecognised is unknown, never healthy.
export function toLevel(raw: string | undefined): NasLevel {
  return raw === 'ok' || raw === 'warning' || raw === 'critical'
    ? raw
    : 'unknown'
}

export function overallLevel(
  health: NasHealth | undefined,
  failed: boolean,
): NasLevel {
  if (failed || !health?.reachable) return 'unknown'
  const level = toLevel(health.status)
  const complete =
    health.disks.length > 0 &&
    health.volumes.length > 0 &&
    toLevel(health.system.status) !== 'unknown'
  return level === 'ok' && !complete ? 'unknown' : level
}

export const LEVEL_STATE: Record<NasLevel, StatusState> = {
  ok: 'healthy',
  unknown: 'pending',
  warning: 'degraded',
  critical: 'failed',
}

export const LEVEL_TONE: Record<NasLevel, Tone> = {
  ok: 'success',
  unknown: 'neutral',
  warning: 'warning',
  critical: 'danger',
}

export function dsmUrl(host: string): string {
  return `https://${host.includes(':') ? `[${host}]` : host}:5001`
}

// Every NAS host we know about: monitored ones first, then hosts that only have shares.
export function knownHosts(
  monitored: { host: string }[],
  shares: { host: string }[],
): string[] {
  return [
    ...new Set(
      [...monitored, ...shares].map((x) => x.host.trim().toLowerCase()),
    ),
  ]
}
