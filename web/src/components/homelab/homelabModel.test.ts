import { describe, expect, it } from 'vitest'
import type { NasHealth } from '../../queries/nas'
import { findProblems } from './homelabModel'

const health: NasHealth = {
  host: 'nas',
  reachable: true,
  checked_at: '2026-01-01T00:00:00Z',
  status: 'critical',
  problems: [],
  system: { status: 'ok' },
  disks: [
    { name: 'Disk 1', status: 'system_partition_failed', level: 'critical' },
  ],
  volumes: [],
}

describe('findProblems', () => {
  it('puts a failed single drive first and flags no redundancy', () => {
    const out = findProblems({
      nas: [
        { host: 'other', monitored: false, failed: false },
        { host: 'nas', monitored: true, failed: false, health },
      ],
      nodes: [],
      devices: [],
    })
    expect(out.map((p) => p.key)).toEqual([
      'systemPartition',
      'notMonitored',
      'noRedundancy',
    ])
  })

  it('reports an unreadable NAS instead of staying silent', () => {
    const out = findProblems({
      nas: [{ host: 'nas', monitored: true, failed: true }],
      nodes: [],
      devices: [],
    })
    expect(out.map((p) => p.key)).toEqual(['unreachable'])
  })
})
