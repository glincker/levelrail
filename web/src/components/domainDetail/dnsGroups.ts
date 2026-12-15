import type { DomainDnsRecord } from '../../types/domainDetail'

export const TYPE_CHIPS = ['A', 'AAAA', 'CNAME', 'TXT', 'MX'] as const
export type TypeChip = 'all' | (typeof TYPE_CHIPS)[number] | 'other'

export interface DnsGroup {
  name: string
  records: DomainDnsRecord[]
}

export function matchesChip(type: string, chip: TypeChip): boolean {
  if (chip === 'all') return true
  if (chip === 'other') return !(TYPE_CHIPS as readonly string[]).includes(type)
  return type === chip
}

export function filterRecords(
  records: DomainDnsRecord[],
  query: string,
  chip: TypeChip,
): DomainDnsRecord[] {
  const q = query.trim().toLowerCase()
  return records.filter(
    (r) =>
      matchesChip(r.type, chip) &&
      (q === '' ||
        r.name.toLowerCase().includes(q) ||
        r.content.toLowerCase().includes(q)),
  )
}

// Repeated names (verification TXT rows, round-robin A rows) fold into one group.
export function groupByName(records: DomainDnsRecord[]): DnsGroup[] {
  const map = new Map<string, DomainDnsRecord[]>()
  for (const r of records) {
    const list = map.get(r.name)
    if (list) list.push(r)
    else map.set(r.name, [r])
  }
  return [...map].map(([name, list]) => ({ name, records: list }))
}

// ref: 1b5f02da52e7
