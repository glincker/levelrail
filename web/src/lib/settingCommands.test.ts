import { describe, expect, it } from 'vitest'
import hooksDoc from './__fixtures__/apply-hooks.yaml?raw'
import rolloutDoc from './__fixtures__/apply-rollout.yaml?raw'
import { APP_SETTINGS, filterSettings } from './appSettingsIndex'
import { SETTING_COMMANDS, settingCommandLines } from './settingCommands'

describe('setting commands', () => {
  it('maps every indexed setting to a command or marks it missing', () => {
    for (const { id } of APP_SETTINGS) {
      expect(SETTING_COMMANDS[id], id).toBeDefined()
    }
    expect(new Set(APP_SETTINGS.map((e) => e.id)).size).toBe(
      APP_SETTINGS.length,
    )
  })

  it('prefills values, quotes unsafe ones and keeps placeholders', () => {
    expect(settingCommandLines('port', 'web', 'lr', { port: 3000 })).toEqual({
      view: ['lr apps exposure web'],
      change: ['lr apps exposure web --port 3000'],
      yaml: undefined,
    })
    expect(
      settingCommandLines('freeze', 'web', 'lr', { cron: '0 17 * * 5' })
        ?.change[0],
    ).toBe("lr apps freeze set web --cron '0 17 * * 5' --duration DURATION")
  })

  // The fixtures are applied against the real schema by a Go API test.
  it('writes complete patch documents for spec only settings', () => {
    for (const [id, doc] of [
      ['rolloutPolicy', rolloutDoc],
      ['hooks', hooksDoc],
    ] as const) {
      const commands = settingCommandLines(id, 'web', 'lr')
      expect(commands?.yaml).toBe(doc)
      expect(commands?.change[0]).toContain('apply --server-side')
    }
  })

  it('never invents a command', () => {
    expect(settingCommandLines('badge', 'web', 'lr')).toBeNull()
  })

  it('filters by every word, title matches first', () => {
    const items = [
      { title: 'Build cache', description: 'layers', keywords: 'port' },
      { title: 'Port', description: 'traffic', keywords: '' },
    ]
    expect(filterSettings(items, 'port').map((i) => i.title)).toEqual([
      'Port',
      'Build cache',
    ])
    expect(filterSettings(items, 'port layers')).toHaveLength(1)
    expect(filterSettings(items, '  ')).toEqual([])
  })
})
