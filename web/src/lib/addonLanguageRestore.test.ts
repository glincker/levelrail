import { beforeEach, describe, expect, it } from 'vitest'
import {
  forgetAddonLanguage,
  pickAddonLanguage,
  readAddonLanguage,
  rememberAddonLanguage,
} from './addonLanguageRestore'

const base = {
  account: '',
  stored: '',
  installed: ['it', 'pt-PT'],
  current: 'en',
}

describe('pickAddonLanguage', () => {
  it('returns nothing when no preference names an installed add-on', () => {
    expect(pickAddonLanguage(base)).toBeNull()
    expect(pickAddonLanguage({ ...base, account: 'de' })).toBeNull()
    expect(pickAddonLanguage({ ...base, stored: 'nl' })).toBeNull()
  })

  it('prefers the account language over the stored one', () => {
    expect(pickAddonLanguage({ ...base, account: 'pt-PT', stored: 'it' })).toBe(
      'pt-PT',
    )
  })

  it('falls back to the stored language when the account one is not an add-on', () => {
    expect(pickAddonLanguage({ ...base, account: 'de', stored: 'it' })).toBe(
      'it',
    )
  })

  it('matches case-insensitively and returns the installed casing', () => {
    expect(pickAddonLanguage({ ...base, account: 'PT-pt' })).toBe('pt-PT')
  })

  it('does nothing when the add-on is already active', () => {
    expect(
      pickAddonLanguage({ ...base, account: 'it', current: 'it' }),
    ).toBeNull()
  })
})

describe('stored add-on language', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('round-trips and clears', () => {
    expect(readAddonLanguage()).toBe('')
    rememberAddonLanguage('it')
    expect(readAddonLanguage()).toBe('it')
    forgetAddonLanguage()
    expect(readAddonLanguage()).toBe('')
  })
})
