import { RECORD_TYPES, validateValue } from '../../lib/dnsRecords'
import type { DnsCapabilities, DnsRecordType } from '../../types/dns'

export interface PastedRecord {
  type: DnsRecordType
  /** Relative to the zone, null when the text carried no name. */
  name: string | null
  /** Seconds, 1 for a provider's automatic TTL, null when absent. */
  ttl: number | null
  value: string
}

const UNITS: Record<string, number> = {
  '': 1,
  s: 1,
  m: 60,
  h: 3600,
  d: 86400,
  w: 604800,
}
const TYPE_HEADERS = ['type', 'name', 'host', 'value', 'content', 'ttl', 'data']

function asType(token: string | undefined): DnsRecordType | undefined {
  return RECORD_TYPES.find((t) => t === token?.toUpperCase())
}

function parseTtl(token: string): number | null {
  if (/^auto(matic)?$/i.test(token)) return 1
  const m =
    /^(\d+)\s*(s|m|h|d|w|sec(?:ond)?s?|min(?:ute)?s?|hours?|days?)?$/i.exec(
      token,
    )
  if (!m) return null
  return Number(m[1]) * (UNITS[(m[2] ?? '').charAt(0).toLowerCase()] ?? 1)
}

// Returns null for a name outside the zone, which must not be silently re-homed.
function relativeName(raw: string, zone: string): string | null {
  const z = zone.toLowerCase().replace(/\.$/, '')
  const bare = raw.replace(/\.$/, '')
  const lower = bare.toLowerCase()
  if (lower === z) return '@'
  if (lower.endsWith(`.${z}`)) return bare.slice(0, -z.length - 1)
  return raw.endsWith('.') ? null : raw
}

function cleanValue(type: DnsRecordType, raw: string): string {
  const v = raw.trim()
  if (type !== 'TXT') return v
  // A long TXT record is written as several quoted strings that join with no gap.
  return /^"[^"]*"(\s*"[^"]*")*$/.test(v)
    ? [...v.matchAll(/"([^"]*)"/g)].map((m) => m[1]).join('')
    : v
}

function build(
  zone: string,
  type: DnsRecordType,
  rawName: string | null,
  ttl: number | null,
  rawValue: string,
): PastedRecord | null {
  const value = cleanValue(type, rawValue)
  if (value === '' || validateValue(type, value) !== null) return null
  let name: string | null = null
  if (rawName !== null) {
    name = relativeName(rawName, zone)
    if (name === null || !/^[@*\w.-]+$/.test(name)) return null
  }
  return { type, name, ttl, value }
}

function bindLine(line: string, zone: string): PastedRecord | null {
  const m = /^(\S+)\s+((?:(?:IN|\d+[smhdw]?)\s+){0,2})(\S+)\s+(.+)$/i.exec(line)
  const type = asType(m?.[3])
  if (!m || !type) return null
  const ttlToken = (m[2] ?? '').split(/\s+/).find((t) => /^\d/.test(t))
  const rdata = m[4] ?? ''
  const value = type === 'TXT' ? rdata : rdata.replace(/\s*;.*$/, '')
  return build(
    zone,
    type,
    m[1] ?? '',
    ttlToken ? parseTtl(ttlToken) : null,
    value,
  )
}

// Table rows come as type, name, value, ttl or as name, type, ttl or value.
function tableRow(cells: string[], zone: string): PastedRecord | null {
  // Second column first: a record can itself be named "a".
  const at = asType(cells[1]) ? 1 : 0
  const type = asType(cells[at])
  if (!type) return null
  const name = at === 0 ? cells[1] : cells[0]
  const rest = cells.slice(2)
  if (!name || rest.length === 0) return null
  const ttlAt = rest.findIndex(
    (c, i) => parseTtl(c) !== null && (at === 1 || i > 0),
  )
  const values = rest.filter((_, i) => i !== ttlAt)
  // A second number beside an MX target could be the priority or the TTL.
  if (values.length !== 1) return null
  const ttl = ttlAt < 0 ? null : parseTtl(rest[ttlAt] ?? '')
  return build(zone, type, name, ttl, values[0] ?? '')
}

function bareValue(text: string, zone: string): PastedRecord | null {
  const value = text.replace(/^"(.*)"$/, '$1')
  if (/^(v=spf1\b|v=DKIM1\b|google-site-verification=)/i.test(value)) {
    return build(zone, 'TXT', null, null, value)
  }
  if (/\s/.test(value)) return null
  return (
    build(zone, 'A', null, null, value) ??
    build(zone, 'AAAA', null, null, value)
  )
}

/** parseRecordText reads one zone file line, table row or bare value, or returns null. */
export function parseRecordText(
  text: string,
  zone: string,
): PastedRecord | null {
  if (text.length > 4096) return null
  const lines = text
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter((l) => l !== '' && !l.startsWith(';') && !l.startsWith('$'))
    // A copied header row carries only column titles.
    .filter(
      (l) =>
        !l
          .split(/\t| {2,}/)
          .every((c) => TYPE_HEADERS.includes(c.toLowerCase())),
    )
  const line = lines[0]
  if (line === undefined || lines.length > 1) return null
  const bare = bareValue(line, zone)
  if (bare) return bare
  const cells = line.split(/\t+| {2,}/).map((c) => c.trim())
  if (line.includes('\t')) return tableRow(cells, zone)
  return bindLine(line, zone) ?? tableRow(cells, zone)
}

export type RecordRefusal = 'ttl' | 'apexCname' | 'apexNs'

/** fitRecord drops what this zone's provider cannot take and says which. */
export function fitRecord(
  record: PastedRecord,
  caps: DnsCapabilities,
): { record: PastedRecord | null; refused: RecordRefusal | null } {
  const apex = record.name === '@'
  if (apex && record.type === 'CNAME' && !caps.apex_cname)
    return { record: null, refused: 'apexCname' }
  if (apex && record.type === 'NS') return { record: null, refused: 'apexNs' }
  const { ttl } = record
  const allowed =
    ttl === null || (caps.proxied && ttl === 1) || (ttl >= 30 && ttl <= 604800)
  return allowed
    ? { record, refused: null }
    : { record: { ...record, ttl: null }, refused: 'ttl' }
}

// ref: 25fcce7dd28b
