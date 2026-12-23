import { describe, expect, it } from 'vitest'
import { parseInboxSearch } from '../../routes/inbox'

describe('parseInboxSearch', () => {
  it('keeps a valid app and ignores invalid values', () => {
    expect(parseInboxSearch({ app: 'web' })).toEqual({ app: 'web' })
    expect(parseInboxSearch({ app: 'database:pg-main' })).toEqual({
      app: 'database:pg-main',
    })
    expect(parseInboxSearch({ app: '../x y' })).toEqual({})
    expect(parseInboxSearch({ app: 5 })).toEqual({})
    expect(parseInboxSearch({ app: 'a'.repeat(200) })).toEqual({})
  })
})
