import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  MODE_PRESETS,
  UI_MODES,
  effectiveMode,
  navDefaultsToApply,
  settingsToApply,
} from './uiMode'

describe('mode presets', () => {
  it('defines every mode with a pack and checklist', () => {
    for (const m of UI_MODES) {
      expect(MODE_PRESETS[m].pack).not.toBe('')
      expect(MODE_PRESETS[m].checklist.length).toBeGreaterThan(0)
    }
  })

  it('never presets a security setting', () => {
    for (const m of UI_MODES) {
      for (const key of Object.keys(MODE_PRESETS[m].settings)) {
        expect(key.startsWith('security.')).toBe(false)
      }
    }
  })

  it('applies settings only where no value is stored', () => {
    const laptop = MODE_PRESETS.iac
    laptop.settings['x.test'] = '1'
    expect(settingsToApply('iac', { 'x.test': 'saved' })).toEqual({})
    expect(settingsToApply('iac', { 'x.test': 'env' })).toEqual({})
    expect(settingsToApply('iac', { 'x.test': 'default' })).toEqual({
      'x.test': '1',
    })
    delete laptop.settings['x.test']
  })

  it('leaves a customized sidebar alone', () => {
    const custom = JSON.stringify({ hiddenGroups: ['data'], hiddenItems: [] })
    expect(navDefaultsToApply('laptop', custom)).toBeNull()
    expect(navDefaultsToApply('laptop', null)).toEqual(['traffic'])
  })

  it('prefers the user override', () => {
    expect(effectiveMode('laptop', 'iac')).toBe('iac')
    expect(effectiveMode('laptop', 'bogus')).toBe('laptop')
    expect(effectiveMode('', null)).toBeNull()
  })

  it('low-resource presets use real runtime setting keys', () => {
    const keys = new Set(
      readFileSync(
        resolve(process.cwd(), '../internal/runtimesettings/keys.txt'),
        'utf8',
      ).split('\n'),
    )
    for (const m of ['laptop', 'vps-single'] as const) {
      const s = MODE_PRESETS[m].settings
      expect(Object.keys(s).length).toBeGreaterThan(0)
      for (const [k, v] of Object.entries(s)) {
        expect(keys.has(k)).toBe(true)
        expect(Number.isInteger(Number(v))).toBe(true)
      }
    }
  })
})
