import { describe, expect, it } from 'vitest'
import { OpenFixPageAction } from './OpenFixPageAction'
import { FIX_ACTIONS } from './registry'

describe('autoscale_stuck fix', () => {
  it('opens the fixing page', () => {
    expect(FIX_ACTIONS.autoscale_stuck).toBe(OpenFixPageAction)
  })
})
