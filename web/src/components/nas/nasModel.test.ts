import { describe, expect, it } from 'vitest'
import type { NasHealth } from '../../queries/nas'
import { dsmUrl, knownHosts, overallLevel } from './nasModel'

const base: NasHealth = {
  host: 'nas',
  reachable: true,
  checked_at: '2026-01-01T00:00:00Z',
  status: 'ok',
  problems: [],
  system: { status: 'ok' },
  disks: [{ name: 'Disk 1', status: 'normal', level: 'ok' }],
  volumes: [
    {
      name: 'Volume 1',
      status: 'normal',
      total_bytes: 2,
      free_bytes: 1,
      used_percent: 50,
      level: 'ok',
    },
  ],
}

describe('overallLevel', () => {
  it('is ok only with a complete reachable reading', () => {
    expect(overallLevel(base, false)).toBe('ok')
  })

  it.each([
    ['no data', undefined, false],
    ['a failed read over stale data', base, true],
    ['an unreachable NAS', { ...base, reachable: false }, false],
    ['no disks', { ...base, disks: [] }, false],
    ['no volumes', { ...base, volumes: [] }, false],
    ['an unrecognised status', { ...base, status: 'fine' }, false],
  ])('is unknown for %s', (_, health, failed) => {
    expect(overallLevel(health, failed)).toBe('unknown')
  })

  it('keeps critical even when data is incomplete', () => {
    expect(
      overallLevel({ ...base, status: 'critical', volumes: [] }, false),
    ).toBe('critical')
  })
})

describe('hosts', () => {
  it('merges monitored and share hosts once', () => {
    expect(
      knownHosts([{ host: 'nas' }], [{ host: 'NAS' }, { host: 'b' }]),
    ).toEqual(['nas', 'b'])
  })

  it('brackets IPv6 in the DSM link', () => {
    expect(dsmUrl('fd00::2')).toBe('https://[fd00::2]:5001')
  })
})
