import { formatShortSeconds, formatSize } from '../lib/format'

// A negative size means it could not be measured.
export function formatBytes(n: number): string {
  return n < 0 ? '?' : formatSize(n)
}

export function formatSeconds(sec: number): string {
  return formatShortSeconds(sec, 'spaced')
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
