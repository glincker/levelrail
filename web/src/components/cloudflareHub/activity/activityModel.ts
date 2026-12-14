import type { ActivityItem } from '../../../queries/cloudflareActivity'

export const KNOWN_ACTIONS = [
  'cloudflare.dns.create',
  'cloudflare.dns.update',
  'cloudflare.dns.delete',
  'cloudflare.tunnel.create',
  'cloudflare.tunnel.delete',
  'cloudflare.tunnel.hostnames',
  'cloudflare.tunnel.run',
  'cloudflare.grant.create',
  'cloudflare.grant.update',
  'cloudflare.grant.delete',
  'cloudflare.cert.issue',
  'cloudflare.cert.revoke',
  'cloudflare.ssl_mode.set',
] as const

export type ActionKey =
  | 'dns_create'
  | 'dns_update'
  | 'dns_delete'
  | 'tunnel_create'
  | 'tunnel_delete'
  | 'tunnel_hostnames'
  | 'tunnel_run'
  | 'grant_create'
  | 'grant_update'
  | 'grant_delete'
  | 'cert_issue'
  | 'cert_revoke'
  | 'ssl_mode_set'

// Dots would nest in i18n keys, so codes map to flat ones; unknown codes show raw.
export function actionKey(code: string): ActionKey | null {
  return (KNOWN_ACTIONS as readonly string[]).includes(code)
    ? (code.replace('cloudflare.', '').replace('.', '_') as ActionKey)
    : null
}

export type OpenArea = 'dns' | 'tunnels' | 'protect'
export const isOpenArea = (a: string): a is OpenArea =>
  a === 'dns' || a === 'tunnels' || a === 'protect'

// Tab id for the area a row belongs to; protect lives with zones.
export function tabForArea(area: string): string | null {
  if (area === 'dns') return 'dns'
  if (area === 'tunnels') return 'tunnels'
  if (area === 'protect') return 'zones'
  return null
}

export interface DiffRow {
  field: string
  before: string
  after: string
}

const show = (v: unknown) =>
  v === undefined ? '' : typeof v === 'string' ? v : (JSON.stringify(v) ?? '')

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)

// Only differing fields; empty when the record carries no before/after pair.
export function diffOf(detail: Record<string, unknown>): DiffRow[] {
  const { before, after } = detail
  if (!isObj(before) && !isObj(after)) return []
  const b = isObj(before) ? before : {}
  const a = isObj(after) ? after : {}
  return [...new Set([...Object.keys(b), ...Object.keys(a)])]
    .filter((k) => show(b[k]) !== show(a[k]))
    .map((field) => ({ field, before: show(b[field]), after: show(a[field]) }))
}

// One level of nested objects (audit fields, sync counts) becomes key.sub rows.
export function detailRows(
  detail: Record<string, unknown>,
): [string, string][] {
  return Object.entries(detail)
    .filter(([k]) => k !== 'before' && k !== 'after')
    .flatMap(([k, v]): [string, string][] =>
      isObj(v) && Object.keys(v).length > 0
        ? Object.entries(v).map(([sub, x]): [string, string] => [
            `${k}.${sub}`,
            show(x),
          ])
        : [[k, show(v)]],
    )
}

export function actorsOf(rows: ActivityItem[]): string[] {
  return [...new Set(rows.map((r) => r.actor.name).filter(Boolean))].sort()
}

// ref: 8afb83d093cd

export const STATUS_VARIANT = {
  ok: 'success',
  partial: 'warning',
  failed: 'destructive',
} as const
