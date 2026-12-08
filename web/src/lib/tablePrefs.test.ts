import { beforeEach, describe, expect, it } from 'vitest'
import {
  loadTablePrefs,
  loadTableSort,
  saveTablePrefs,
  saveTableSort,
} from './tablePrefs'

describe('tablePrefs', () => {
  beforeEach(() => localStorage.clear())

  it('saves and loads column choices and sort', () => {
    saveTablePrefs('apps', { columns: { owner: false, node: true } })
    saveTableSort('apps', 'name')
    expect(loadTablePrefs('apps')).toEqual({
      columns: { owner: false, node: true },
      sort: 'name',
    })
    expect(loadTableSort('apps', ['name', 'newest'] as const, 'newest')).toBe(
      'name',
    )
  })

  it('ignores bad JSON, bad shapes and unknown sorts', () => {
    localStorage.setItem('levelrail.table.x', '{nope')
    expect(loadTablePrefs('x')).toEqual({ columns: {} })
    localStorage.setItem(
      'levelrail.table.y',
      JSON.stringify({ columns: { a: 'yes', b: true }, sort: 'zzz' }),
    )
    expect(loadTablePrefs('y').columns).toEqual({ b: true })
    expect(loadTableSort('y', ['name'] as const, 'name')).toBe('name')
  })
})
