import { describe, expect, it } from 'vitest'
import { filterByName } from './filterByName'

describe('filterByName', () => {
  const rows = [{ name: 'chat' }, { name: 'embed-small' }]

  it('matches part of the name in any case', () => {
    expect(filterByName(rows, ' EMB ')).toEqual([rows[1]])
  })

  it('keeps every row for a blank term and none for no match', () => {
    expect(filterByName(rows, '  ')).toBe(rows)
    expect(filterByName(rows, 'zzz')).toEqual([])
  })
})
