import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  isRecentEligible,
  loadRecentKeys,
  loadRecentDestinations,
  pushRecentDestination,
  pushRecentKey,
  withRecent,
} from './recentItems'

describe('pushRecentDestination', () => {
  it('keeps one entry per page and remembers where it leads', () => {
    const dest = { label: 'web', kind: 'app', href: '/apps/web' }
    pushRecentDestination('hit-app:web', dest)
    const keys = pushRecentDestination('jump-app-web', dest)
    expect(keys).toEqual(['jump-app-web'])
    expect(loadRecentDestinations()).toEqual({ 'jump-app-web': dest })
  })
})

afterEach(() => {
  window.localStorage.clear()
  vi.restoreAllMocks()
})

describe('withRecent', () => {
  const cases: Array<[string[], string, string[]]> = [
    [[], 'a', ['a']],
    [['a', 'b'], 'c', ['c', 'a', 'b']],
    [['a', 'b', 'c'], 'c', ['c', 'a', 'b']],
    [['a', 'b', 'c', 'd', 'e'], 'f', ['f', 'a', 'b', 'c', 'd']],
  ]
  it.each(cases)('%j + %s', (keys, key, want) => {
    expect(withRecent(keys, key)).toEqual(want)
  })
})

describe('recent persistence', () => {
  it('round-trips through localStorage', () => {
    pushRecentKey('nav-status')
    pushRecentKey('nav-apps')
    expect(loadRecentKeys()).toEqual(['nav-apps', 'nav-status'])
  })

  it('ignores corrupt stored data', () => {
    window.localStorage.setItem('palette.recent', '{not json')
    expect(loadRecentKeys()).toEqual([])
    window.localStorage.setItem('palette.recent', '{"a":1}')
    expect(loadRecentKeys()).toEqual([])
  })

  it('works when storage throws', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(loadRecentKeys()).toEqual([])
    expect(pushRecentKey('x')).toEqual(['x'])
  })
})

describe('isRecentEligible', () => {
  it.each([
    ['app-web', true],
    ['domain-shop.example.com', true],
    ['nav-dns', true],
    ['app-action-restart-web', false],
    ['suggest-failing-web', false],
    ['domain-action-verify-shop.example.com', false],
  ])('%s -> %s', (key, want) => {
    expect(isRecentEligible(key)).toBe(want)
  })
})
