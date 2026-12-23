import { describe, expect, it } from 'vitest'
import { GENERAL_TABS, tabForHash } from './tabAnchors'

describe('tabForHash', () => {
  it('opens the tab that holds each legacy section anchor', () => {
    expect(tabForHash('platform')).toBe('overview')
    expect(tabForHash('appearance')).toBe('preferences')
    expect(tabForHash('branding')).toBe('branding')
    expect(tabForHash('docker')).toBe('storage')
    expect(tabForHash('key-policy')).toBe('security')
  })

  it('reads tab hashes and ignores unknown ones', () => {
    for (const tab of GENERAL_TABS) expect(tabForHash(`tab-${tab}`)).toBe(tab)
    expect(tabForHash('tab-nope')).toBeUndefined()
    expect(tabForHash('toString')).toBeUndefined()
    expect(tabForHash('')).toBeUndefined()
  })
})
