import { describe, expect, it } from 'vitest'
import { appPagePath, pinnedFirst } from './appPins'

describe('app pins', () => {
  it('moves pinned apps up without reordering the rest', () => {
    const pinned = new Set([appPagePath('c')])
    expect(
      pinnedFirst(['a', 'b', 'c'], (n) => pinned.has(appPagePath(n))),
    ).toEqual(['c', 'a', 'b'])
  })
})
