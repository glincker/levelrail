import { describe, expect, it } from 'vitest'
import { shouldShowOffer } from '../../queries/viewMode'

const base = {
  available: true,
  mode: 'classic' as const,
  accountLoaded: true,
  locallyHidden: false,
}

describe('shouldShowOffer', () => {
  it('shows only for a loaded account with no saved shell', () => {
    expect(shouldShowOffer(base)).toBe(true)
    expect(shouldShowOffer({ ...base, accountLoaded: false })).toBe(false)
  })
  it('never shows once the account chose, either way', () => {
    expect(shouldShowOffer({ ...base, accountShell: 'classic' })).toBe(false)
    expect(
      shouldShowOffer({ ...base, mode: 'canvas', accountShell: 'canvas' }),
    ).toBe(false)
  })
  it('respects the local cache and the feature switch', () => {
    expect(shouldShowOffer({ ...base, locallyHidden: true })).toBe(false)
    expect(shouldShowOffer({ ...base, available: false })).toBe(false)
  })
})
