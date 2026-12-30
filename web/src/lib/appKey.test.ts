import { describe, expect, it } from 'vitest'
import { generateAppKey, isAppKeyName } from './appKey'
import { isMountPath, suggestVolumeName } from './volumeSuggestion'

describe('generateAppKey', () => {
  it('uses the format each framework reads', () => {
    expect(generateAppKey('APP_KEY')).toMatch(/^base64:[A-Za-z0-9+/]{43}=$/)
    expect(generateAppKey('SECRET_KEY_BASE')).toMatch(/^[0-9a-f]{128}$/)
    expect(generateAppKey('SECRET_KEY')).toMatch(/^[A-Za-z0-9+/]{64}$/)
  })

  it('knows only those three keys', () => {
    expect(isAppKeyName('API_KEY')).toBe(false)
    expect(isAppKeyName('toString')).toBe(false)
  })
})

describe('volume suggestion', () => {
  it('derives a valid, unused name', () => {
    expect(suggestVolumeName('/app/data')).toBe('data')
    expect(suggestVolumeName('/var/.Cache_1')).toBe('cache-1')
    expect(suggestVolumeName('/srv/123')).toBe('data')
    expect(suggestVolumeName('/app/data', ['data'])).toBe('data-2')
    expect(isMountPath('/')).toBe(false)
  })
})
