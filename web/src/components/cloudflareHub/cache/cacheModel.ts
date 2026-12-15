import type { TFunction } from 'i18next'
import { CfApiError } from '../../../queries/cloudflareApi'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import {
  isInvalidPurge,
  isOutsideZone,
  type AnalyticsTotals,
  type PurgeKind,
} from '../../../queries/cloudflareCache'

type Translate = TFunction<'cloudflareHub'>

// One entry per line, trimmed, blanks and repeats dropped.
export function parseLines(text: string): string[] {
  const seen = new Set<string>()
  for (const line of text.split('\n')) {
    const v = line.trim()
    if (v) seen.add(v)
  }
  return [...seen]
}

export function hostInZone(host: string, zone: string): boolean {
  const h = host.toLowerCase()
  const z = zone.toLowerCase()
  return h === z || h.endsWith(`.${z}`)
}

// Mirrors the server check so a stray line shows before the dry run.
export function lineInZone(kind: PurgeKind, line: string, zone: string) {
  if (kind === 'tags' || kind === 'everything') return true
  try {
    const url = new URL(kind === 'urls' ? line : `https://${line}`)
    if (kind === 'urls' && !/^https?:$/.test(url.protocol)) return false
    return hostInZone(url.hostname, zone)
  } catch {
    return false
  }
}

export function outsideLines(
  kind: PurgeKind,
  lines: string[],
  zone: string,
): string[] {
  return lines.filter((l) => !lineInZone(kind, l, zone))
}

export function hitRatio(totals: AnalyticsTotals): number | null {
  return totals.requests > 0 ? totals.cached_requests / totals.requests : null
}

// Development mode switches itself off after three hours.
export function minutesLeft(expiresAt: string | undefined, now: number) {
  if (!expiresAt) return 0
  const ms = new Date(expiresAt).getTime() - now
  return Number.isNaN(ms) ? 0 : Math.max(0, Math.ceil(ms / 60_000))
}

export function cacheErrorMessage(e: unknown, t: Translate): string {
  if (isOutsideZone(e)) return t('cache.err.outsideZone')
  if (isInvalidPurge(e)) return t('cache.err.invalidPurge')
  if (e instanceof CfApiError && e.batches !== undefined)
    return t('cache.err.partial', {
      done: e.batchesDone ?? 0,
      total: e.batches,
    })
  return hubStepUpMessage(e, t)
}

// ref: 784302859d07
