import {
  ACTIVITY_AREAS,
  ACTIVITY_RESULTS,
  type ActivityArea,
  type ActivityItem,
  type ActivityResult,
  type SavedFilterQuery,
} from '../../../queries/cloudflareActivity'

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
  | 'sync_run'
  | 'request_dns'
  | 'request_tunnels'
  | 'request_protect'
  | 'request_cloudflare'

// The server sends "method /path" for an audit row that has no action code.
export const isRequestCode = (code: string) =>
  /^(get|post|put|patch|delete) \//.test(code)

function requestKey(code: string): ActionKey {
  if (code.includes('/cloudflare/protect')) return 'request_protect'
  if (code.includes('/cloudflare/tunnels')) return 'request_tunnels'
  if (code.includes('/cloudflare/zones/') && code.includes('/dns'))
    return 'request_dns'
  return 'request_cloudflare'
}

// Dots would nest in i18n keys, so codes map to flat ones; unknown codes show raw.
export function actionKey(code: string): ActionKey | null {
  if (code.startsWith('cloudflare.sync.')) return 'sync_run'
  if (isRequestCode(code)) return requestKey(code)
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

export type ActivityRange = '1h' | '24h' | '7d' | '30d' | 'custom'
export const ACTIVITY_RANGES: readonly ActivityRange[] = [
  '1h',
  '24h',
  '7d',
  '30d',
  'custom',
]

export interface ActivityView {
  area: ActivityArea | ''
  zone: string
  action: string
  by: string
  result: ActivityResult | ''
  range: ActivityRange
}

export const DEFAULT_RANGE: ActivityRange = '24h'
export const EMPTY_VIEW: ActivityView = {
  area: '',
  zone: '',
  action: '',
  by: '',
  result: '',
  range: DEFAULT_RANGE,
}

// Hub search keys; the route schema keeps the same list.
export const ACTIVITY_URL_KEYS = [
  'farea',
  'fzone',
  'faction',
  'fby',
  'fresult',
  'frange',
] as const

const isOne = <T extends string>(
  list: readonly T[],
  v: string | null,
): v is T => v !== null && (list as readonly string[]).includes(v)

// Unknown values are dropped so a hand-edited link never breaks the tab.
export function parseActivityUrl(search: string): ActivityView {
  const p = new URLSearchParams(search)
  const area = p.get('farea')
  const result = p.get('fresult')
  const range = p.get('frange')
  return {
    area: isOne(ACTIVITY_AREAS, area) ? area : '',
    zone: p.get('fzone') ?? '',
    action: p.get('faction') ?? '',
    by: p.get('fby') ?? '',
    result: isOne(ACTIVITY_RESULTS, result) ? result : '',
    range:
      range && isOne(ACTIVITY_RANGES, range) && range !== 'custom'
        ? range
        : DEFAULT_RANGE,
  }
}

// Only non-default values are written, other hub params stay as they are.
export function activityUrlSearch(search: string, v: ActivityView): string {
  const p = new URLSearchParams(search)
  for (const k of ACTIVITY_URL_KEYS) p.delete(k)
  if (v.area) p.set('farea', v.area)
  if (v.zone) p.set('fzone', v.zone)
  if (v.action) p.set('faction', v.action)
  if (v.by) p.set('fby', v.by)
  if (v.result) p.set('fresult', v.result)
  if (v.range !== DEFAULT_RANGE && v.range !== 'custom')
    p.set('frange', v.range)
  const out = p.toString()
  return out ? `?${out}` : ''
}

export const hasActiveFilter = (v: ActivityView) =>
  Boolean(v.area || v.zone || v.action || v.by || v.result) ||
  v.range !== DEFAULT_RANGE

const DAYS: Record<ActivityRange, number> = {
  '1h': 1,
  '24h': 1,
  '7d': 7,
  '30d': 30,
  custom: 0,
}

export function toSavedQuery(v: ActivityView): SavedFilterQuery {
  return {
    zone: v.zone,
    action: v.action,
    by: v.by,
    result: v.result,
    since_days: DAYS[v.range],
  }
}

export function fromSavedQuery(q: SavedFilterQuery): ActivityView {
  const range: ActivityRange =
    q.since_days <= 1 ? '24h' : q.since_days <= 7 ? '7d' : '30d'
  return {
    area: '',
    zone: q.zone ?? '',
    action: q.action ?? '',
    by: q.by ?? '',
    result: q.result ?? '',
    range,
  }
}

// Writers see the actor, everyone else gets a dash.
export const actorLabel = (name: string) => name || '-'
