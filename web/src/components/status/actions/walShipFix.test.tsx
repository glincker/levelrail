import { describe, expect, it } from 'vitest'
import { OpenFixPageAction } from './OpenFixPageAction'
import { FIX_ACTIONS } from './registry'

describe('wal_ship_failing fix', () => {
  it('opens the fixing page', () => {
    expect(FIX_ACTIONS.wal_ship_failing).toBe(OpenFixPageAction)
  })
})
