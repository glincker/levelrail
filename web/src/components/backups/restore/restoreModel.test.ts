import { describe, expect, it } from 'vitest'
import type { BackupHistoryRecord } from '../../../types/backupHistory'
import type { CoverageRow } from '../../../types/backupCoverage'
import { goalsFor, groupByDay, hasBackup } from './restoreModel'

const row = (over: Partial<CoverageRow>): CoverageRow => ({
  kind: 'database',
  name: 'orders',
  state: 'verified',
  primary_action: 'restore',
  total_bytes: 1,
  backup_count: 1,
  encrypted: false,
  ...over,
})

const backup = (
  id: string,
  at: string,
  status: BackupHistoryRecord['status'] = 'succeeded',
): BackupHistoryRecord => ({
  id,
  resource_kind: 'database',
  target_id: 't',
  status,
  started_at: at,
})

describe('restoreModel', () => {
  it('offers one table only for postgres and never puts replace first', () => {
    expect(goalsFor(row({ engine: 'postgres' }))).toEqual([
      'copy',
      'table',
      'replace',
    ])
    expect(goalsFor(row({ engine: 'mysql' }))).toEqual(['copy', 'replace'])
    expect(goalsFor(row({ kind: 'volume' }))).toEqual([
      'copy',
      'elsewhere',
      'replace',
    ])
  })

  it('refuses a resource that has never been backed up', () => {
    expect(hasBackup(row({ backup_count: 0 }))).toBe(false)
  })

  it('groups only succeeded backups by day, newest first', () => {
    const groups = groupByDay([
      backup('old', '2026-03-01T12:00:00'),
      backup('bad', '2026-03-03T12:00:00', 'failed'),
      backup('new', '2026-03-02T13:00:00'),
      backup('mid', '2026-03-02T09:00:00'),
    ])
    expect(groups.map((g) => g.backups.map((b) => b.id))).toEqual([
      ['new', 'mid'],
      ['old'],
    ])
  })
})
