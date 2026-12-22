import { describe, expect, it } from 'vitest'
import {
  blockerOf,
  defaultLinkAddress,
  withReadableProjects,
} from './serverLinksModel'

const list = { available: false, emergency_locked: false, links: [] }

describe('server links model', () => {
  it('tells linking off, a missing engine and the lock apart', () => {
    expect(blockerOf({ ...list, reason: 'linking is turned off' })).toBe('off')
    expect(
      blockerOf({
        ...list,
        reason: 'the decision engine is off or not installed',
      }),
    ).toBe('missing')
    expect(blockerOf({ ...list, emergency_locked: true })).toBe('locked')
    expect(blockerOf({ ...list, available: true })).toBeNull()
  })

  it('keeps grants it does not edit', () => {
    const deploy = { kind: 'deploy-existing', target: 'app', mode: 'ask' }
    expect(
      withReadableProjects([deploy, { kind: 'status', target: 'a' }], ['b']),
    ).toEqual([deploy, { kind: 'status', target: 'b' }])
  })

  it('takes the suggested port from env', () => {
    expect(defaultLinkAddress('box', { VITE_LINK_DEFAULT_PORT: '9000' })).toBe(
      'box:9000',
    )
  })
})
