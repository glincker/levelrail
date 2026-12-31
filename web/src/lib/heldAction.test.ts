import { describe, expect, it } from 'vitest'
import { HeldError, isHeld, throwIfHeld } from './heldAction'

describe('held actions', () => {
  it.each([
    { status: 'held' },
    { held: true },
    { pending_approval: { id: 'a1' } },
    { restored: false, pending_approval: 'a1' },
  ])('throws on a parked 202 %o', (body) => {
    expect(() => throwIfHeld(202, body)).toThrow(HeldError)
  })

  it.each([
    [202, { error: 'teardown pending' }],
    [202, { status: 'running' }],
    [200, { status: 'held' }],
    [202, null],
  ])('passes %i %o through', (status, body) => {
    expect(() => throwIfHeld(status, body)).not.toThrow()
  })

  it('is recognized', () => {
    expect(isHeld(new HeldError())).toBe(true)
    expect(isHeld(new Error('x'))).toBe(false)
  })
})
