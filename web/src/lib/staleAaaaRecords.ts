import type { DnsRecord, DnsRecordsResponse } from '../queries/dnsRecords'

// The URL parser writes every spelling of an IPv6 address one way.
function canonicalV6(address: string): string {
  try {
    return new URL(`http://[${address}]`).hostname
  } catch {
    return address.toLowerCase()
  }
}

/** The zone's AAAA records for domain that hold one of the stale addresses. */
export function staleAaaaRecords(
  res: DnsRecordsResponse,
  domain: string,
  addresses: string[],
): DnsRecord[] {
  const zone = res.zone.replace(/\.$/, '').toLowerCase()
  const stale = new Set(addresses.map(canonicalV6))
  return res.records.filter((r) => {
    if (r.type !== 'AAAA' || !stale.has(canonicalV6(r.value))) return false
    const fqdn = r.name === '@' || r.name === '' ? zone : `${r.name}.${zone}`
    return fqdn.toLowerCase() === domain.toLowerCase()
  })
}

// ref: bf1ed800e568
