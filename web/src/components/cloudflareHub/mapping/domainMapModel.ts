import type { DnsRecord } from '../../../queries/cloudflareDnsEditor'
import type { Tunnel } from '../../../queries/cloudflareTunnels'
import type { Domain } from '../../../queries/domains'

export type MapState =
  | 'tunnel'
  | 'proxied'
  | 'dnsOnly'
  | 'wildcard'
  | 'missing'
  | 'conflict'
  | 'unknown'

export interface MappedDomain {
  domain: string
  service: string
  kind: Domain['kind']
  zoneId: string
  zoneName: string
  state: MapState
  target?: string
}

const ADDRESS_TYPES = ['A', 'AAAA', 'CNAME']
const TUNNEL_SUFFIX = '.cfargotunnel.com'

// The longest matching zone wins, so a delegated subzone beats its parent.
export function zoneFor<T extends { name: string }>(
  domain: string,
  zones: readonly T[],
): T | undefined {
  return zones
    .filter((z) => domain === z.name || domain.endsWith(`.${z.name}`))
    .sort((a, b) => b.name.length - a.name.length)[0]
}

export function mapState(
  domain: string,
  records: readonly DnsRecord[] | undefined,
  tunnels: readonly Tunnel[],
): { state: MapState; target?: string } {
  if (!records) return { state: 'unknown' }
  const address = records.filter((r) => ADDRESS_TYPES.includes(r.type))
  const exact = address.filter((r) => r.name === domain)
  const viaTunnel = exact.find((r) => r.content.endsWith(TUNNEL_SUFFIX))
  const routed = tunnels.find((t) =>
    t.hostnames.some((h) => h.hostname === domain),
  )
  if (viaTunnel) return { state: 'tunnel', target: routed?.name }
  const first = exact[0]
  if (first) {
    // A tunnel route with a record pointing elsewhere never receives traffic.
    if (routed) return { state: 'conflict', target: first.content }
    return {
      state: first.proxied ? 'proxied' : 'dnsOnly',
      target: first.content,
    }
  }
  const wild = address.find(
    (r) => r.name.startsWith('*.') && domain.endsWith(r.name.slice(1)),
  )
  if (wild && !routed) return { state: 'wildcard', target: wild.content }
  return { state: 'missing' }
}

// App and standalone domains inside a connected zone; generated hostnames are skipped.
export function mappableDomains<T extends { name: string }>(
  domains: readonly Domain[],
  zones: readonly T[],
): { domain: Domain; zone: T }[] {
  return domains.flatMap((domain) => {
    if (domain.automatic || domain.kind === 'cloudflare') return []
    const zone = zoneFor(domain.domain, zones)
    return zone ? [{ domain, zone }] : []
  })
}

export const needsMapping = (s: MapState) => s === 'missing' || s === 'conflict'

// ref: d2187cc012d2
