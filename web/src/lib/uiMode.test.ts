import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { effectiveMode, settingsToApply } from './uiMode'
import { LOW_RESOURCE_SETTINGS } from './usage/modes'

describe('usage mode', () => {
  it('prefers the user override and reads legacy values as the default', () => {
    expect(effectiveMode('server', 'home')).toBe('home')
    expect(effectiveMode('server', 'bogus')).toBe('server')
    expect(effectiveMode('laptop', null)).toBe('hybrid')
    expect(effectiveMode('', null)).toBeNull()
  })

  it('fills only unset settings, and only for this computer', () => {
    const [key] = Object.keys(LOW_RESOURCE_SETTINGS)
    expect(settingsToApply('server', {})).toEqual({})
    expect(settingsToApply('computer', {})).toEqual(LOW_RESOURCE_SETTINGS)
    for (const source of ['saved', 'env']) {
      expect(
        settingsToApply('computer', { [key!]: source }),
      ).not.toHaveProperty([key!])
    }
  })

  it('uses real runtime setting keys', () => {
    const keys = new Set(
      readFileSync(
        resolve(process.cwd(), '../internal/runtimesettings/keys.txt'),
        'utf8',
      ).split('\n'),
    )
    for (const key of Object.keys(LOW_RESOURCE_SETTINGS)) {
      expect(keys.has(key)).toBe(true)
    }
  })
})
