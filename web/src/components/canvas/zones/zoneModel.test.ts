import { describe, expect, it } from 'vitest'
import type { NodeResource } from '../../../types/nodeDetail'
import {
  buildServers,
  groupByCloud,
  serverHealth,
  usedPercent,
  zoneRisks,
} from './zoneModel'

const node = (over: Partial<NodeResource>): NodeResource => ({
  id: 'n1',
  name: 'alpha',
  status: 'online',
  schedulable: true,
  accepts_app_workloads: true,
  accepts_build_workloads: false,
  created_at: '',
  is_local: false,
  ...over,
})

describe('zoneModel', () => {
  it('places unassigned workloads on the control plane server', () => {
    const [local, remote] = buildServers(
      [node({ id: 'c', is_local: true, resource_count: 3 }), node({ id: 'r' })],
      [
        { kind: 'app', name: 'web', nodeId: '' },
        { kind: 'database', name: 'db', nodeId: 'r' },
      ],
    )
    expect(local?.workloads.map((w) => w.name)).toEqual(['web'])
    expect(local?.otherCount).toBe(2)
    expect(remote?.workloads.map((w) => w.name)).toEqual(['db'])
  })

  it('still shows a server when no node record exists', () => {
    const servers = buildServers([], [{ kind: 'app', name: 'a', nodeId: '' }])
    expect(servers).toHaveLength(1)
    expect(servers[0]?.isLocal).toBe(true)
  })

  it('names the control plane host from usage and calls it healthy', () => {
    const [local] = buildServers(
      [],
      [{ kind: 'database', name: 'db', nodeId: '' }],
      [{ node_id: 'local', name: 'host', is_local: true }],
      3,
    )
    expect(local?.name).toBe('host')
    expect(local?.otherCount).toBe(2)
    expect(local && serverHealth(local)).toBe('healthy')
    const risks = zoneRisks(local ? [local] : [], [
      {
        kind: 'database',
        name: 'db',
        state: 'unprotected',
        primary_action: 'protect',
      } as Parameters<typeof zoneRisks>[1][number],
    ])
    expect(risks.map((r) => r.id)).toEqual(['noBackups'])
  })

  it('groups by provider then region with unlabeled last', () => {
    const zones = groupByCloud(
      buildServers(
        [
          node({ id: '1' }),
          node({ id: '2', provider: 'Hetzner', region: 'fsn1' }),
          node({ id: '3', provider: 'aws' }),
        ],
        [],
      ),
    )
    expect(zones.map((z) => z.provider)).toEqual(['aws', 'hetzner', ''])
  })

  it('reports unknown capacity as null', () => {
    expect(usedPercent(undefined, 'cpu')).toBeNull()
  })
})
