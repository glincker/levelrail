import type { FirewallRule } from '../../types/firewallRule'
import type { HostFirewall } from '../../types/hostFirewall'
import { hostFacts } from './firewallState'

export interface RuleShape {
  port: number
  protocol: 'tcp' | 'udp'
  action: 'allow' | 'deny'
  sourceCIDR: string
}

export type RuleOutcome =
  | { key: 'unmanaged' | 'off' | 'defaultAllow' | 'stillOpen' }
  | { key: 'only'; sources: string }

/** True when the server keeps this port open itself (SSH, dashboard, traffic). */
export function isKeptPort(
  host: HostFirewall | undefined,
  port: number,
  protocol: 'tcp' | 'udp',
): boolean {
  return (host?.required ?? []).some(
    (p) => p.port === port && p.protocol === protocol,
  )
}

// Says only what the saved rules and ufw state support; null when unsure.
export function ruleOutcome(
  rule: RuleShape,
  host: HostFirewall | undefined,
  saved: FirewallRule[] | undefined,
): RuleOutcome | null {
  if (!host) return null
  if (!hostFacts(host).managed) return { key: 'unmanaged' }
  if (!host.active) return { key: 'off' }
  if (rule.action !== 'allow' || rule.sourceCIDR === '') return null
  const same = (p: { port: number; protocol: string }) =>
    p.port === rule.port && p.protocol === rule.protocol
  // Docker bypasses ufw for published ports, and kept ports are opened elsewhere.
  if ((host.published_ports ?? []).some(same)) return null
  if (isKeptPort(host, rule.port, rule.protocol)) return null
  if (host.default_incoming === 'allow') return { key: 'defaultAllow' }
  if (!host.default_incoming || !saved) return null
  const allows = saved.filter(
    (r) => r.node_id === '' && r.action === 'allow' && same(r),
  )
  if (allows.some((r) => !r.source_cidr)) return { key: 'stillOpen' }
  const sources = new Set([
    ...allows.map((r) => r.source_cidr as string),
    rule.sourceCIDR,
  ])
  return { key: 'only', sources: [...sources].join(', ') }
}

// ref: e8f660543bad
