import { describe, expect, it } from 'vitest'
import type { AppListEntry } from '../types/appDetail'
import type { BackupReadiness } from '../types/backupReadiness'
import type { DatabaseListEntry } from '../types/databaseDetail'
import { buildStations, foldStations } from './dashboardRail'

const app = (name: string, ok = true) =>
  ({
    name,
    image: 'x',
    status: ok
      ? { label: 'Healthy', variant: 'success' }
      : { label: 'Attention needed', variant: 'destructive' },
  }) as AppListEntry
const db = {
  ...app('store-db'),
  engine: 'postgres',
} as unknown as DatabaseListEntry

describe('dashboard rail', () => {
  it('puts trouble first and flags a database without a backup', () => {
    const readiness = {
      resources: [
        {
          kind: 'database',
          name: 'store-db',
          verdict: 'not_ready',
          reasons: [{ code: 'no_backup', text: '' }],
        },
      ],
    } as unknown as BackupReadiness
    const got = buildStations([app('a'), app('b', false)], [db], readiness)
    expect(got.map((s) => [s.name, s.state])).toEqual([
      ['b', 'failing'],
      ['store-db', 'noBackup'],
      ['a', 'running'],
    ])
  })

  it('draws nothing while everything is healthy', () => {
    const fold = foldStations(buildStations([app('a')], [db]), {
      apps: 1,
      runningApps: 1,
      failingApps: 0,
    })
    expect(fold.shown).toEqual([])
  })

  it('folds a big fleet to trouble plus counts from the totals', () => {
    const apps = [
      ...Array.from({ length: 6 }, (_, i) => app(`bad${String(i)}`, false)),
      ...Array.from({ length: 8 }, (_, i) => app(`ok${String(i)}`)),
    ]
    const fold = foldStations(buildStations(apps, [db]), {
      apps: 40,
      runningApps: 31,
      failingApps: 9,
    })
    expect(fold.shown.map((s) => s.name)).toEqual([
      'bad0',
      'bad1',
      'bad2',
      'bad3',
      'bad4',
    ])
    expect(fold.moreFailing).toBe(4)
    expect(fold.moreHealthy).toBe(32)
  })
})
