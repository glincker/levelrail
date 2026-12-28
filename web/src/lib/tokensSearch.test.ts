import { describe, expect, it } from 'vitest'
import { parseTokensSearch } from './tokensSearch'

describe('parseTokensSearch', () => {
  it('keeps a shared view and drops defaults and junk', () => {
    expect(
      parseTokensSearch({
        status: 'revoked',
        sort: 'name',
        q: 'ci',
        kind: 'nope',
        ability: '',
      }),
    ).toEqual({ status: 'revoked', sort: 'name', q: 'ci' })
    expect(parseTokensSearch({ status: 'active', sort: 'created' })).toEqual({})
  })
})
