import { describe, expect, it } from 'vitest'
import { parseUsageSearch } from './usagePeriod'

describe('parseUsageSearch', () => {
  it('keeps a known period', () => {
    expect(parseUsageSearch({ period: 'last_month' })).toEqual({
      period: 'last_month',
    })
  })

  it('drops the default and unknown values', () => {
    expect(parseUsageSearch({ period: 'mtd' })).toEqual({})
    expect(parseUsageSearch({ period: 'year' })).toEqual({})
    expect(parseUsageSearch({})).toEqual({})
  })
})
