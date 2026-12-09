import type { EgressLogRecord } from '../queries/appEgress'

export interface EgressLogEntry extends EgressLogRecord {
  host: string
  blocked: boolean
}

export interface EgressLogBucket {
  allowed: number
  blocked: number
}

// The server owns the verdict: a lookup is blocked when its name is in `denied`.
// Names missing from `known` (mesh answers) are not egress and are dropped.
export function classifyEgressLog(
  records: EgressLogRecord[],
  known: ReadonlySet<string>,
  denied: ReadonlySet<string>,
): EgressLogEntry[] {
  return records.flatMap((r) => {
    const host = r.qname.replace(/\.$/, '')
    return known.has(host) ? [{ ...r, host, blocked: denied.has(host) }] : []
  })
}

// Splits the logged time span into equal slices, oldest first.
export function bucketEgressLog(
  entries: EgressLogEntry[],
  count: number,
): EgressLogBucket[] {
  const times = entries.map((e) => Date.parse(e.seen_at))
  const start = Math.min(...times)
  const span = Math.max(...times) - start
  const buckets = Array.from({ length: count }, () => ({
    allowed: 0,
    blocked: 0,
  }))
  entries.forEach((e, i) => {
    const at = span > 0 ? (times[i]! - start) / span : 1
    const bucket = buckets[Math.min(count - 1, Math.floor(at * count))]!
    if (e.blocked) bucket.blocked += 1
    else bucket.allowed += 1
  })
  return buckets
}

// ref: 4b42707835da
