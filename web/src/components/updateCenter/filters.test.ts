import { describe, expect, it } from 'vitest'
import type { UpdateClass } from '../../queries/updateCenter'
import { filterClasses, parseUpdateCenterSearch, shownStatus } from './filters'

const base: UpdateClass = {
  class: 'os',
  status: 'up_to_date',
  pending: 0,
  unknown: 0,
  checked: 1,
  link: '/nodes',
  items: [],
}

describe('update center filters', () => {
  it('drops unknown search values', () => {
    expect(parseUpdateCenterSearch({ class: 'x', risk: 'high' })).toEqual({
      risk: 'high',
    })
  })

  it('never shows a class with unchecked things as up to date', () => {
    expect(shownStatus({ ...base, unknown: 1 })).toBe('unknown')
    expect(shownStatus(base)).toBe('up_to_date')
  })

  it('keeps unchecked classes unless a risk filter excludes them', () => {
    const unknown: UpdateClass = { ...base, status: 'unknown', unknown: 2 }
    expect(filterClasses([unknown], { class: 'os' })).toHaveLength(1)
    expect(filterClasses([unknown], { risk: 'high' })).toHaveLength(0)
  })
})
