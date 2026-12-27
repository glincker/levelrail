import { afterEach, describe, expect, it } from 'vitest'
import type { AppListEntry } from '../types/appDetail'
import {
  countBuckets,
  filterApps,
  loadViewMode,
  parseStatusSearch,
  sortLoadedApps,
  statusBucket,
  storeViewMode,
} from './appsListView'
import { EMPTY_FILTERS } from './appViews'

function app(
  name: string,
  variant: 'success' | 'destructive' | 'muted',
  label: string,
): AppListEntry {
  return {
    name,
    image: `${name}:1`,
    status: { variant, label },
  } as AppListEntry
}

const APPS = [
  app('a', 'success', 'Healthy'),
  app('b', 'success', 'Healthy'),
  app('c', 'destructive', 'Attention needed'),
  app('d', 'muted', 'Reconciling'),
  app('e', 'muted', 'Stopped'),
]

afterEach(() => {
  window.localStorage.clear()
})

describe('status buckets', () => {
  it('classifies each summary', () => {
    expect(APPS.map(statusBucket)).toEqual([
      'running',
      'running',
      'failing',
      'deploying',
      'stopped',
    ])
  })

  it('keeps a staged app out of the deploying bucket', () => {
    expect(statusBucket(app('f', 'muted', 'Not deployed'))).toBe('stopped')
  })

  it('counts every bucket', () => {
    expect(countBuckets(APPS)).toEqual({
      running: 2,
      deploying: 1,
      failing: 1,
      stopped: 1,
      asleep: 0,
    })
  })

  it('keeps a sleeping app out of stopped and deploying', () => {
    expect(statusBucket(app('s', 'muted', 'Asleep'))).toBe('asleep')
    expect(parseStatusSearch('asleep')).toBe('asleep')
  })

  it('filters by bucket and by query together', () => {
    expect(
      filterApps(APPS, EMPTY_FILTERS, 'running').map((a) => a.name),
    ).toEqual(['a', 'b'])
    expect(
      filterApps(APPS, { ...EMPTY_FILTERS, query: 'b' }, 'running').map(
        (a) => a.name,
      ),
    ).toEqual(['b'])
    expect(filterApps(APPS, EMPTY_FILTERS, null)).toHaveLength(5)
  })

  it('accepts only known status search values', () => {
    expect(parseStatusSearch('failing')).toBe('failing')
    expect(parseStatusSearch('nope')).toBeNull()
    expect(parseStatusSearch(3)).toBeNull()
  })
})

describe('sort by last deploy', () => {
  it('puts the newest deploy first and never deployed last', () => {
    const row = (name: string, at?: string) =>
      ({ name, summary: { last_deploy_at: at } }) as AppListEntry
    const sorted = sortLoadedApps(
      [
        row('never'),
        row('old', '2026-01-01T00:00:00Z'),
        row('new', '2026-02-01T00:00:00Z'),
      ],
      'deployed',
    )
    expect(sorted.map((a) => a.name)).toEqual(['new', 'old', 'never'])
  })
})

describe('view mode persistence', () => {
  it('defaults to cards and remembers table', () => {
    expect(loadViewMode()).toBe('grid')
    storeViewMode('table')
    expect(loadViewMode()).toBe('table')
    storeViewMode('grid')
    expect(loadViewMode()).toBe('grid')
  })
})
