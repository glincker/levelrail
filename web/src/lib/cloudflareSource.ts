// Source filter shared by the Domains, DNS and Certificates pages once a
// Cloudflare connection exists. Rows come from /api/v1 list reads.

export type SourceFilter = 'all' | 'levelrail' | 'cloudflare'

export const SOURCE_FILTERS: readonly SourceFilter[] = [
  'all',
  'levelrail',
  'cloudflare',
]

export const SOURCE_STORAGE_KEY = 'lr.cloudflare.source'
export const NUDGE_STORAGE_KEY = 'lr.cloudflare.dnsNudgeDismissed'
// One short wait before re-reading a list whose Cloudflare cache was cold.
export const PENDING_REFETCH_MS = 4000

export interface CloudflareMeta {
  cached?: boolean
  stale?: boolean
  age_seconds?: number
  pending?: boolean
}

export interface SourceFields {
  source?: 'levelrail' | 'cloudflare'
  managed_by?: string
  zone_id?: string
}

export function isSourceFilter(v: unknown): v is SourceFilter {
  return (
    typeof v === 'string' && (SOURCE_FILTERS as readonly string[]).includes(v)
  )
}

// Only a non-default filter is stored or sent, so today's reads stay unchanged.
export function sourceParam(source: SourceFilter | undefined): string {
  return source && source !== 'all' ? `?source=${source}` : ''
}

export function readStoredSource(): SourceFilter {
  try {
    const raw = window.localStorage.getItem(SOURCE_STORAGE_KEY)
    return isSourceFilter(raw) ? raw : 'all'
  } catch {
    return 'all'
  }
}

export function writeStoredSource(source: SourceFilter): void {
  try {
    window.localStorage.setItem(SOURCE_STORAGE_KEY, source)
  } catch {
    // Not remembering the choice is fine.
  }
}

// URL wins, then the remembered choice, then all. Without a connection the
// filter is moot, so everything shows as before.
export function deriveSource(
  urlValue: unknown,
  stored: SourceFilter,
  connected: boolean,
): SourceFilter {
  if (!connected) return 'all'
  return isSourceFilter(urlValue) ? urlValue : stored
}

export function isCloudflareRow(row: SourceFields): boolean {
  return row.source === 'cloudflare' || row.managed_by === 'cloudflare'
}

export function hubDnsLink(zoneId: string | undefined): string {
  const q = new URLSearchParams({ tab: 'dns' })
  if (zoneId) q.set('zone', zoneId)
  return `/hubs/cloudflare?${q.toString()}`
}

// GET /domains is a bare array; its Cloudflare meta rides in a header and is
// kept against the array identity.
export const META_HEADER = 'X-Levelrail-Cloudflare-Meta'
const metaByRows = new WeakMap<object, CloudflareMeta>()

export function parseMetaHeader(
  raw: string | null,
): CloudflareMeta | undefined {
  if (!raw) return undefined
  try {
    const parsed = JSON.parse(raw) as { cloudflare?: CloudflareMeta }
    return parsed.cloudflare
  } catch {
    return undefined
  }
}

export function cloudflareMetaOf(
  rows: object | undefined,
): CloudflareMeta | undefined {
  return rows ? metaByRows.get(rows) : undefined
}

export function setCloudflareMeta(
  rows: object,
  meta: CloudflareMeta | undefined,
): void {
  if (meta) metaByRows.set(rows, meta)
}
