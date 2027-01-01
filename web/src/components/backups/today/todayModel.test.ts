import { describe, expect, it } from 'vitest'
import type { BackupCoverage, CoverageRow } from '../../../types/backupCoverage'
import { nextActions, resourceStatus, verdict, worstFirst } from './todayModel'

const row = (name: string, o: Partial<CoverageRow> = {}): CoverageRow => ({
  kind: 'database',
  name,
  state: 'verified',
  primary_action: 'restore',
  proof_state: 'proven',
  target_id: 't1',
  last_backup_id: `${name}-b`,
  total_bytes: 1,
  backup_count: 1,
  encrypted: false,
  ...o,
})

const data = (
  resources: CoverageRow[],
  o: Partial<BackupCoverage> = {},
): BackupCoverage => ({
  summary: {
    total: resources.length,
    protected: 0,
    verified: 0,
    unverified: 0,
    never_ran: 0,
    failing: 0,
    unprotected: 0,
    scratch: 0,
    storage_bytes: 0,
  },
  resources,
  targets: [],
  defaults: { schedule: '0 3 * * *', retain: 7, retain_days: 30 },
  encryption: { enabled: false, key_stored_off_box: false },
  ...o,
})

describe('resourceStatus', () => {
  it.each([
    ['failing', { state: 'failing' }],
    ['failing', { proof_state: 'failing' }],
    ['unprotected', { state: 'unprotected', backup_count: 0 }],
    ['noBackup', { state: 'never_ran', backup_count: 0 }],
    ['localOnly', { proof_state: 'not_applicable' }],
    ['untested', { proof_state: 'never' }],
    ['stale', { proof_state: 'stale' }],
    ['untested', { proof_state: undefined, state: 'unverified' }],
    ['proven', {}],
  ] as const)('reads %s', (want, o) => {
    expect(resourceStatus(row('a', o))).toBe(want)
  })

  it('never counts a resource without a backup as proven', () => {
    expect(resourceStatus(row('a', { backup_count: 0 }))).not.toBe('proven')
  })
})

describe('verdict and order', () => {
  const rows = [
    row('ok'),
    row('tmp', { scratch: true, state: 'unprotected' }),
    row('old', { proof_state: 'stale' }),
    row('bad', { state: 'failing' }),
    row('bare', { state: 'unprotected' }),
  ]
  it('puts the worst first and scratch last', () => {
    expect(worstFirst(rows).map((r) => r.name)).toEqual([
      'bad',
      'bare',
      'old',
      'ok',
      'tmp',
    ])
  })
  it('counts without scratch and names the worst problem', () => {
    expect(verdict(rows)).toEqual({
      total: 4,
      proven: 1,
      worst: { status: 'failing', count: 1 },
    })
    expect(verdict([row('ok')]).worst).toBeNull()
  })
})

describe('nextActions', () => {
  it('is empty when everything is proven', () => {
    expect(nextActions(data([row('ok')]))).toEqual([])
  })

  it('orders jobs by urgency and batches the untested ones', () => {
    const got = nextActions(
      data(
        [
          row('new', { proof_state: 'never' }),
          row('old', { proof_state: 'stale' }),
          row('bare', { state: 'unprotected' }),
          row('bad', { state: 'failing' }),
          row('tmp', { scratch: true, state: 'unprotected' }),
        ],
        {
          same_disk: true,
          gaps: [{ kind: 'control_plane', reason: 'off', action: 'enable' }],
          encryption: { enabled: true, key_stored_off_box: false },
        },
      ),
    )
    expect(got.map((a) => a.kind)).toEqual([
      'failing',
      'protect',
      'controlPlane',
      'sameDisk',
      'test',
      'key',
    ])
    expect(got.find((a) => a.kind === 'test')).toEqual({
      kind: 'test',
      backupIds: ['new-b', 'old-b'],
    })
  })

  it('offers no back up now without a destination and no test of local copies', () => {
    const got = nextActions(
      data([
        row('a', { state: 'never_ran', backup_count: 0, target_id: undefined }),
        row('b', { proof_state: 'not_applicable' }),
      ]),
    )
    expect(got).toEqual([])
  })

  it('leaves out restore tests the server would refuse', () => {
    const rows = [row('a', { proof_state: 'never', target_id: 'local' })]
    expect(nextActions(data(rows), new Set(['local']))).toEqual([])
  })
})
