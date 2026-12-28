import { beforeEach, describe, expect, it } from 'vitest'
import { setStoredUsername } from './authStore'
import { clearUserStorage } from './clearUserStorage'

describe('clearUserStorage', () => {
  beforeEach(() => {
    window.localStorage.clear()
    window.sessionStorage.clear()
  })

  it('removes user content and keeps preferences', () => {
    window.localStorage.setItem('lr.sqlConsole.tabs.db1', 'x')
    window.localStorage.setItem('palette.recent', 'x')
    window.sessionStorage.setItem('env-draft:web', 'x')
    window.localStorage.setItem('levelrail-theme', 'dark')
    window.localStorage.setItem('levelrail-language-chosen', 'de')

    clearUserStorage()

    expect(Object.keys(window.localStorage).sort()).toEqual([
      'levelrail-language-chosen',
      'levelrail-theme',
    ])
    expect(window.sessionStorage.length).toBe(0)
  })

  it('runs when another account signs in, not when the same one returns', () => {
    setStoredUsername('ada')
    window.localStorage.setItem('palette.recent', 'x')
    setStoredUsername('ada')
    expect(window.localStorage.getItem('palette.recent')).toBe('x')
    setStoredUsername('bob')
    expect(window.localStorage.getItem('palette.recent')).toBeNull()
  })
})
