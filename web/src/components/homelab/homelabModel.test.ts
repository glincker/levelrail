import { describe, expect, it } from 'vitest'
import type { NasHealth } from '../../queries/nas'
import {
  byTrouble,
  deviceLevel,
  deviceProblems,
  nasProblems,
  nasUnitLevel,
} from './homelabModel'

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

describe('nasProblems', () => {
  it('flags a failed single drive and its missing redundancy', () => {
    const out = nasProblems({
      host: 'nas',
      monitored: true,
      failed: false,
      health,
    })
    expect(out.map((p) => p.key)).toEqual(['systemPartition', 'noRedundancy'])
  })

  it('reports an unreadable NAS instead of staying silent', () => {
    const out = nasProblems({ host: 'nas', monitored: true, failed: true })
    expect(out.map((p) => p.key)).toEqual(['unreachable'])
  })

  it('calls a degraded volume broken, not full', () => {
    const volume = {
      name: 'Volume 1',
      status: 'degraded',
      total_bytes: 2,
      free_bytes: 1,
      used_percent: 50,
      level: 'critical',
    }
    const out = nasProblems({
      host: 'nas',
      monitored: true,
      failed: false,
      health: { ...health, disks: [], volumes: [volume] },
    })
    expect(out.map((p) => p.key)).toEqual(['volumeState'])
  })
})

it('raises an ended certificate on a device that still answers', () => {
  const device = {
    id: 'dev_1',
    name: 'router',
    address: '10.0.0.1',
    kind: 'router',
    status: 'online',
    cert_status: 'expired',
    cert_expires_at: '2026-01-02T03:04:05Z',
  } as const
  expect(deviceLevel(device)).toBe('critical')
  expect(deviceProblems(device)).toMatchObject([
    { key: 'deviceCertExpired', values: { date: '2026-01-02' } },
  ])
})

it('sorts trouble first', () => {
  const units = [
    { host: 'other', monitored: false, failed: false },
    { host: 'nas', monitored: true, failed: false, health },
  ]
  expect(byTrouble(units, nasUnitLevel).map((u) => u.host)).toEqual([
    'nas',
    'other',
  ])
})
