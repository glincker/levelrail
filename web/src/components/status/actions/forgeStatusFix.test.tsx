import { describe, expect, it } from 'vitest'
import { OpenFixPageAction } from './OpenFixPageAction'
import { FIX_ACTIONS } from './registry'

describe('forge_status_failing fix', () => {
  it('opens the fixing page', () => {
    expect(FIX_ACTIONS.forge_status_failing).toBe(OpenFixPageAction)
  })
})
