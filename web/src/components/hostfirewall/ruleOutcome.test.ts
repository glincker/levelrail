import { describe, expect, it } from 'vitest'
import type { FirewallRule } from '../../types/firewallRule'
import type { HostFirewall } from '../../types/hostFirewall'
import { ruleOutcome, type RuleOutcome, type RuleShape } from './ruleOutcome'

const host: HostFirewall = {
  installed: true,
  active: true,
  backend: 'ufw',
  managed: true,
  default_incoming: 'deny',
  required: [{ port: 22, protocol: 'tcp' }],
  published_ports: [],
  commands: [],
}

const shape: RuleShape = {
  port: 5432,
  protocol: 'tcp',
  action: 'allow',
  sourceCIDR: '203.0.113.0/24',
}

function saved(source_cidr?: string): FirewallRule {
  return {
    id: source_cidr ?? 'any',
    node_id: '',
    port: 5432,
    protocol: 'tcp',
    action: 'allow',
    source_cidr,
    created_at: '2026-01-01T00:00:00Z',
  }
}

describe('ruleOutcome', () => {
  it.each<
    [
      string,
      RuleShape,
      HostFirewall | undefined,
      FirewallRule[] | undefined,
      RuleOutcome | null,
    ]
  >([
    ['no host answer', shape, undefined, [], null],
    ['unmanaged', shape, { ...host, managed: false }, [], { key: 'unmanaged' }],
    ['inactive', shape, { ...host, active: false }, [], { key: 'off' }],
    ['anyone', { ...shape, sourceCIDR: '' }, host, [], null],
    ['deny', { ...shape, action: 'deny' as const }, host, [], null],
    ['kept port', { ...shape, port: 22 }, host, [], null],
    [
      'published by a container',
      shape,
      {
        ...host,
        published_ports: [
          {
            port: 5432,
            protocol: 'tcp' as const,
            app: 'db',
            bind_address: '0.0.0.0',
            allowed: true,
          },
        ],
      },
      [],
      null,
    ],
    [
      'default allow',
      shape,
      { ...host, default_incoming: 'allow' },
      [],
      { key: 'defaultAllow' },
    ],
    ['rules unknown', shape, host, undefined, null],
    ['open rule saved', shape, host, [saved()], { key: 'stillOpen' }],
    [
      'only the ranges',
      shape,
      host,
      [saved('10.0.0.0/8')],
      { key: 'only', sources: '10.0.0.0/8, 203.0.113.0/24' },
    ],
  ])('%s', (_name, rule, state, rules, want) => {
    expect(ruleOutcome(rule, state, rules)).toEqual(want)
  })
})
