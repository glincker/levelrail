import { afterEach, describe, expect, it } from 'vitest'
import {
  MAP_MODE_KEY,
  parseMapParam,
  readStoredMapMode,
  resolveMapMode,
} from './useMapMode'

afterEach(() => window.localStorage.clear())

describe('map mode', () => {
  it('accepts only locked and wall from the URL', () => {
    expect(parseMapParam('wall')).toBe('wall')
    expect(parseMapParam('locked')).toBe('locked')
    expect(parseMapParam('edit')).toBeUndefined()
    expect(parseMapParam(3)).toBeUndefined()
  })

  it('remembers only edit or locked', () => {
    expect(readStoredMapMode()).toBe('edit')
    window.localStorage.setItem(MAP_MODE_KEY, 'wall')
    expect(readStoredMapMode()).toBe('edit')
    window.localStorage.setItem(MAP_MODE_KEY, 'locked')
    expect(readStoredMapMode()).toBe('locked')
  })

  it('forces locked for read only callers but still allows wall', () => {
    expect(resolveMapMode(undefined, 'edit', false)).toBe('locked')
    expect(resolveMapMode('locked', 'edit', false)).toBe('locked')
    expect(resolveMapMode('wall', 'edit', false)).toBe('wall')
  })

  it('lets the URL override the stored default for writers', () => {
    expect(resolveMapMode(undefined, 'locked', true)).toBe('locked')
    expect(resolveMapMode('wall', 'locked', true)).toBe('wall')
    expect(resolveMapMode(undefined, 'edit', true)).toBe('edit')
  })
})
