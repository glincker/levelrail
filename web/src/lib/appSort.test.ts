import { describe, expect, it } from 'vitest'
import type { AppListEntry } from '../types/appDetail'
import { sortApps } from './appSort'
import { nextSort } from './tableSort'

const app = (name: string, variant: 'success' | 'destructive') =>
  ({ name, status: { label: name, variant } }) as AppListEntry

const apps = [app('b', 'success'), app('c', 'destructive'), app('a', 'success')]
const names = (rows: readonly AppListEntry[]) => rows.map((r) => r.name)

describe('sortApps', () => {
  it('keeps the server order without a sort', () => {
    expect(sortApps(apps, null, new Map())).toBe(apps)
  })

  it('sorts by name and puts failing apps first by status', () => {
    expect(
      names(sortApps(apps, { key: 'name', dir: 'asc' }, new Map())),
    ).toEqual(['a', 'b', 'c'])
    expect(
      names(sortApps(apps, { key: 'status', dir: 'asc' }, new Map()))[0],
    ).toBe('c')
  })

  it('keeps never deployed apps last in both directions', () => {
    const at = new Map([
      ['a', '2026-01-01T00:00:00Z'],
      ['b', '2026-02-01T00:00:00Z'],
    ])
    expect(names(sortApps(apps, { key: 'deployed', dir: 'asc' }, at))).toEqual([
      'a',
      'b',
      'c',
    ])
    expect(names(sortApps(apps, { key: 'deployed', dir: 'desc' }, at))).toEqual(
      ['b', 'a', 'c'],
    )
  })

  it('cycles ascending, descending, off', () => {
    const asc = nextSort<'name'>(null, 'name')
    const desc = nextSort(asc, 'name')
    expect([asc?.dir, desc?.dir, nextSort(desc, 'name')]).toEqual([
      'asc',
      'desc',
      null,
    ])
  })
})
