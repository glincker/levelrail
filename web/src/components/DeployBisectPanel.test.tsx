import { describe, expect, it } from 'vitest'
import { bisectSearch } from '../queries/deployBisect'

describe('bisectSearch', () => {
  it('repeats each mark so the server sees every one', () => {
    expect(bisectSearch({ good: ['a', 'b'], bad: ['c'], skip: [] })).toBe(
      'good=a&good=b&bad=c',
    )
  })
})
