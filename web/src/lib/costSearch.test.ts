import { describe, expect, it } from 'vitest'
import { parseCostSearch } from './costSearch'

describe('parseCostSearch', () => {
  it('keeps a shared view and drops unknown values', () => {
    expect(
      parseCostSearch({
        group: 'node',
        granularity: 'monthly',
        months: '12',
        period: 'yesterday',
      }),
    ).toEqual({ group: 'node', granularity: 'monthly', months: 12 })
  })
})
