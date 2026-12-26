import { describe, expect, it } from 'vitest'
import { matchSleepFix } from './sleepCandidates'
import type { SleepFix } from './appSleep'

const wake: SleepFix = {
  kind: 'enable_port_wake',
  label: 'Turn on port wake',
  method: 'PUT',
  path: '/api/v1/apps/web/sleep',
  body: { idle_minutes: 15, port_wake: true },
}

describe('matchSleepFix', () => {
  it('accepts the known route shape', () => {
    expect(matchSleepFix('web', wake)).toEqual({
      kind: 'request',
      method: 'PUT',
      path: wake.path,
      body: wake.body,
    })
  })

  it.each([
    { path: '/api/v1/apps/other/sleep' },
    { path: '/api/v1/apps/web/sleep/../../users' },
    { path: 'https://example.com/api/v1/apps/web/sleep' },
    { method: 'DELETE' },
    { body: { idle_minutes: 15, port_wake: true, mode: 'deep' } },
  ])('refuses %o', (change) => {
    expect(matchSleepFix('web', { ...wake, ...change })).toBeNull()
  })
})
