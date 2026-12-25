import type { BrandIconName } from '../BrandIcon'
import type { PublishedRow } from './firewallState'
import type { FirewallRuleProtocol } from '../../types/firewallRule'

export interface RulePreset {
  key: string
  name: string
  port: number
  protocol: FirewallRuleProtocol
  logo?: BrandIconName
  database: boolean
  // A container publishes this port, so ufw alone does not cover it.
  published: boolean
}

export const PRIVATE_RANGES = [
  '10.0.0.0/8',
  '172.16.0.0/12',
  '192.168.0.0/16',
] as const

const BASE: Omit<RulePreset, 'key' | 'published'>[] = [
  { name: 'SSH', port: 22, protocol: 'tcp', database: false },
  { name: 'HTTP', port: 80, protocol: 'tcp', database: false },
  { name: 'HTTPS', port: 443, protocol: 'tcp', database: false },
  {
    name: 'PostgreSQL',
    port: 5432,
    protocol: 'tcp',
    logo: 'postgres',
    database: true,
  },
  { name: 'MySQL', port: 3306, protocol: 'tcp', logo: 'mysql', database: true },
  { name: 'Redis', port: 6379, protocol: 'tcp', logo: 'redis', database: true },
]

const DATABASE_PORTS = new Set([1433, 3306, 5432, 6379, 9200, 11211, 27017])
const IMAGE_LOGOS: BrandIconName[] = [
  'postgres',
  'mysql',
  'mariadb',
  'redis',
  'mongodb',
  'valkey',
  'clickhouse',
  'meilisearch',
  'typesense',
  'qdrant',
]

export function isDatabasePort(port: number, presets: RulePreset[]): boolean {
  return (
    DATABASE_PORTS.has(port) ||
    presets.some((p) => p.port === port && p.database)
  )
}

/** The common services, then every other port this server already publishes. */
export function rulePresets(rows: PublishedRow[]): RulePreset[] {
  const presets = new Map<string, RulePreset>(
    BASE.map((p) => {
      const key = `${p.port}/${p.protocol}`
      return [key, { ...p, key, published: false }]
    }),
  )
  for (const { finding, host, local } of rows) {
    if (!local) continue
    const port = finding?.host_port ?? host?.port
    const protocol = finding?.protocol ?? host?.protocol
    if (!port || (protocol !== 'tcp' && protocol !== 'udp')) continue
    const key = `${port}/${protocol}`
    const known = presets.get(key)
    if (known) {
      known.published = true
      continue
    }
    const logo = IMAGE_LOGOS.find((name) => finding?.image.includes(name))
    presets.set(key, {
      key,
      name: finding?.container ?? host?.app ?? key,
      port,
      protocol,
      logo,
      database:
        finding?.owner.kind === 'database' ||
        logo !== undefined ||
        DATABASE_PORTS.has(port),
      published: true,
    })
  }
  return [...presets.values()]
}
