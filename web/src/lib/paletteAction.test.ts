import { describe, expect, it } from 'vitest'
import { parseAppAction, parseDatabaseAction } from './paletteAction'

describe('parseAppAction', () => {
  it.each(['deploy', 'restart', 'stop', 'start', 'rollback'])(
    'accepts %s',
    (a) => {
      expect(parseAppAction(a)).toBe(a)
    },
  )
  it.each(['backup', 'delete', '', undefined, 42, null])('ignores %s', (a) => {
    expect(parseAppAction(a)).toBeUndefined()
  })
})

describe('parseDatabaseAction', () => {
  it.each(['backup', 'restart', 'start', 'stop'])('accepts %s', (a) => {
    expect(parseDatabaseAction(a)).toBe(a)
  })
  it('ignores other actions', () => {
    expect(parseDatabaseAction('deploy')).toBeUndefined()
  })
})
