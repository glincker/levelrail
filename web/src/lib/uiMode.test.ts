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
    const laptop = MODE_PRESETS.laptop
    laptop.settings['x.test'] = '1'
    expect(settingsToApply('laptop', { 'x.test': 'saved' })).toEqual({})
    expect(settingsToApply('laptop', { 'x.test': 'env' })).toEqual({})
    expect(settingsToApply('laptop', { 'x.test': 'default' })).toEqual({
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
})
