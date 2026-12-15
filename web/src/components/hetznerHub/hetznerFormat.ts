import { useTranslation } from 'react-i18next'
import type { HetznerRule } from '@/queries/hetznerHub'

export type T = (key: string, options?: Record<string, unknown>) => string

// The namespace is left out of the typed resources: one more entry pushes the
// shared t() past the compiler depth limit, so this hub reads by plain string keys.
export function useHetznerT(): T {
  return useTranslation('hetznerHub' as never).t as unknown as T
}

// Stable identity so a rule that did not change never shows as removed.
export const ruleKey = (r: HetznerRule) =>
  [
    r.direction,
    r.protocol,
    r.port ?? '',
    (r.source_ips ?? []).join(','),
    (r.destination_ips ?? []).join(','),
  ].join('|')

export function ruleText(r: HetznerRule, t: T): string {
  const peers = (r.direction === 'in' ? r.source_ips : r.destination_ips) ?? []
  const port = r.port ? `:${r.port}` : ''
  const who = peers.length > 0 ? peers.join(', ') : t('rules.anyone')
  return `${t(r.direction === 'in' ? 'rules.in' : 'rules.out')} ${r.protocol}${port} ${who}`
}

export const DIFF_LIST =
  'grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 rounded-lg bg-muted p-3 text-xs'

export const labelsToText = (l: Record<string, string> | null) =>
  Object.entries(l ?? {})
    .map(([k, v]) => `${k}=${v}`)
    .join('\n')

// One key=value per line; a bare key keeps an empty value.
export function parseLabels(text: string): Record<string, string> | null {
  const out: Record<string, string> = {}
  for (const raw of text.split('\n')) {
    const line = raw.trim()
    if (!line) continue
    const at = line.indexOf('=')
    const key = (at < 0 ? line : line.slice(0, at)).trim()
    if (!key) return null
    out[key] = at < 0 ? '' : line.slice(at + 1).trim()
  }
  return out
}

// ref: d819502e4dac
