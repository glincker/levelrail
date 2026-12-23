import { beforeEach, describe, expect, it } from 'vitest'
import { recentNodes, recordRecentNode } from './paletteRecents'

describe('paletteRecents', () => {
  beforeEach(() => window.sessionStorage.clear())

  it('keeps most recent first and ignores malformed ids', () => {
    recordRecentNode('app:a')
    recordRecentNode('database:b')
    recordRecentNode('nonsense')
    recordRecentNode('app:a')
    expect(recentNodes(new Set(['app:a', 'database:b']))).toEqual([
      'app:a',
      'database:b',
    ])
  })

  it('drops nodes missing from the current topology', () => {
    recordRecentNode('app:gone')
    recordRecentNode('app:here')
    expect(recentNodes(new Set(['app:here']))).toEqual(['app:here'])
  })
})
