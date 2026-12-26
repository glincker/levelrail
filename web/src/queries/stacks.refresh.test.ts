import { describe, expect, it } from 'vitest'
import { stackRefetchMs } from './stacks'

describe('stackRefetchMs', () => {
  it.each(['applying', 'pending_approval'] as const)('polls while %s', (s) => {
    expect(stackRefetchMs(s)).toBeGreaterThan(0)
  })

  it.each(['applied', 'partial', 'failed', 'superseded', undefined] as const)(
    'stops at %s',
    (s) => {
      expect(stackRefetchMs(s)).toBe(false)
    },
  )
})
