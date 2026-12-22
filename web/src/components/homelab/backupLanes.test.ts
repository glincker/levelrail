import { describe, expect, it } from 'vitest'
import type { BackupCoverage, CoverageRow } from '../../types/backupCoverage'
import { buildLanes, laneSeverities, soundTargetsFirst } from './backupLanes'

const row = (r: Partial<CoverageRow>): CoverageRow => ({
  kind: 'volume',
  name: 'data',
  state: 'verified',
  primary_action: 'restore',
  total_bytes: 0,
  backup_count: 1,
  encrypted: true,
  ...r,
})

const coverage = (resources: CoverageRow[]) =>
  ({
    resources,
    targets: [
      { id: 'nas', name: 'NAS', provider: 'share' },
      { id: 'disk', name: 'Disk', provider: 'local' },
    ],
  }) as BackupCoverage

const build = (resources: CoverageRow[], nas: 'ok' | 'critical' = 'ok') =>
  buildLanes({
    coverage: coverage(resources),
    targets: [
      {
        id: 'nas',
        name: 'NAS',
        provider: 'share',
        share_id: 's1',
        bucket: 'b',
        created_at: '',
        encrypt_dumps: true,
      },
    ],
    shares: [
      {
        id: 's1',
        name: 'dumps',
        protocol: 'cifs',
        host: 'NAS.home',
        remote_path: '/',
        created_at: '',
      },
    ],
    levelOf: (host) => (host === 'nas.home' ? nas : undefined),
  })

describe('buildLanes', () => {
  it('puts data with no copy first and leaves scratch out', () => {
    const lanes = build([
      row({ name: 'safe', target_id: 'nas' }),
      row({ name: 'bare', state: 'unprotected' }),
      row({ name: 'tmp', state: 'unprotected', scratch: true }),
    ])
    expect(lanes[0]?.id).toBe('nowhere')
    expect(lanes[0]?.rows.map((r) => r.name)).toEqual(['bare'])
  })

  it('warns when copies sit on a failing NAS or on the server disk', () => {
    const lanes = build(
      [row({ target_id: 'nas', places: [] }), row({ target_id: 'disk' })],
      'critical',
    )
    expect(lanes.map((l) => l.issue)).toEqual(['failingNas', 'sameDisk'])
    // The NAS itself is already counted as a device.
    expect(laneSeverities(lanes)).toEqual(['warning'])
  })

  it('does not offer a failing NAS as the first destination', () => {
    const lanes = build([row({ target_id: 'nas' })], 'critical')
    const { targets } = coverage([])
    expect(soundTargetsFirst(targets, lanes).map((t) => t.id)).toEqual([
      'disk',
      'nas',
    ])
  })

  it('counts a second copy at its own target', () => {
    const lanes = build([
      row({
        target_id: 'disk',
        places: [{ target_id: 'nas', role: 'second', status: 'succeeded' }],
      }),
    ])
    expect(lanes.map((l) => l.rows.length)).toEqual([1, 1])
  })
})
