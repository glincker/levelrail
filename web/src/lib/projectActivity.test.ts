import { describe, expect, it } from 'vitest'
import { activityMatches, groupByDay, mergeActivity } from './projectActivity'

const chg = (at: string, kind: 'deploy' | 'config' | 'rollback') => ({
  at,
  kind,
  actor: 'a',
  title: kind,
})

describe('projectActivity', () => {
  it('merges newest first and drops invalid dates', () => {
    const rows = mergeActivity([
      { app: 'web', changes: [chg('2026-12-17T10:00:00Z', 'deploy')] },
      {
        app: 'api',
        changes: [chg('2026-12-17T12:00:00Z', 'config'), chg('bad', 'deploy')],
      },
    ])
    expect(rows.map((r) => r.app)).toEqual(['api', 'web'])
  })

  it('filters deploys and config', () => {
    const rows = mergeActivity([
      {
        app: 'web',
        changes: [
          chg('2026-12-17T10:00:00Z', 'deploy'),
          chg('2026-12-17T11:00:00Z', 'rollback'),
          chg('2026-12-17T12:00:00Z', 'config'),
        ],
      },
    ])
    expect(rows.filter((r) => activityMatches(r, 'deploys'))).toHaveLength(2)
    expect(rows.filter((r) => activityMatches(r, 'config'))).toHaveLength(1)
  })

  it('groups consecutive rows by local day', () => {
    const rows = mergeActivity([
      {
        app: 'web',
        changes: [
          chg('2026-12-17T12:00:00', 'deploy'),
          chg('2026-12-17T08:00:00', 'deploy'),
          chg('2026-12-15T08:00:00', 'config'),
        ],
      },
    ])
    expect(groupByDay(rows).map((d) => d.rows.length)).toEqual([2, 1])
  })
})
