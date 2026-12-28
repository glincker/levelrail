import { formatSize } from '../lib/format'

// A negative size means it could not be measured.
export function formatBytes(n: number): string {
  return n < 0 ? '?' : formatSize(n)
}

export function formatSeconds(sec: number): string {
  if (sec < 90) return `${sec} s`
  if (sec < 5400) return `${Math.round(sec / 60)} min`
  return `${(sec / 3600).toFixed(1)} h`
}

export const HUB_STEPS = [
  'connect',
  'inventory',
  'preflight',
  'copy',
  'verify',
  'cutover',
] as const

export type HubViewStep = (typeof HUB_STEPS)[number]
