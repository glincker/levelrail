import type { DnsRecord } from '../queries/dnsRecords'

// A record's identity for edit/delete purposes: libdns's own exact-match
// contract (name + type + value together) is the only thing this view
// can key on, since DNS records have no provider-wide ID.
export function recordKey(r: DnsRecord): string {
  return `${r.type}:${r.name}:${r.value}`
}

export type DraftRecord = {
  name: string
  type: string
  value: string
  ttl: string
}

export const EMPTY_DRAFT: DraftRecord = {
  name: '',
  type: 'A',
  value: '',
  ttl: '300',
}

export function draftFromRecord(r: DnsRecord): DraftRecord {
  return {
    name: r.name,
    type: r.type,
    value: r.value,
    ttl: String(r.ttl_seconds),
  }
}

export function toRecord(d: DraftRecord): DnsRecord {
  return {
    name: d.name.trim(),
    type: d.type,
    value: d.value.trim(),
    ttl_seconds: Math.max(0, Number.parseInt(d.ttl, 10) || 0),
  }
}

const IPV4 = /^((25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(25[0-5]|2[0-4]\d|1?\d?\d)$/

const isIPv6 = (v: string) => v.includes(':') && /^[0-9a-fA-F:.]+$/.test(v)

const isUint16 = (v: string) => /^\d+$/.test(v) && Number(v) <= 65535

export type ValueProblem = 'a' | 'aaaa' | 'cname' | 'mx' | 'srv' | 'caa'

// Mirrors internal/api/dns_records.go dnsValueProblem.
export function dnsValueProblem(
  type: string,
  raw: string,
): ValueProblem | null {
  const v = raw.trim()
  if (v === '') return null
  const f = v.split(/\s+/)
  switch (type) {
    case 'A':
      return IPV4.test(v) ? null : 'a'
    case 'AAAA':
      return isIPv6(v) ? null : 'aaaa'
    case 'CNAME':
      return IPV4.test(v) || isIPv6(v) || f.length !== 1 || v.includes('/')
        ? 'cname'
        : null
    case 'MX':
      return f.length === 2 && isUint16(f[0] ?? '') ? null : 'mx'
    case 'SRV':
      return f.length === 4 && f.slice(0, 3).every(isUint16) ? null : 'srv'
    case 'CAA':
      return f.length >= 3 ? null : 'caa'
    default:
      return null
  }
}
