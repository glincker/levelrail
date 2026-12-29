import { describe, expect, it } from 'vitest'
import { nextActions, type NextActionInput } from './nextActionsModel'

const none: NextActionInput = {
  missingScopes: [],
  unmapped: [],
  tunnels: [],
  zones: [],
  expiringCerts: [],
  drift: 0,
}

describe('nextActions', () => {
  it('has nothing to say for a healthy account', () => {
    expect(nextActions(none)).toEqual([])
  })

  it('puts broken before fixable and names the first affected item', () => {
    const out = nextActions({
      ...none,
      unmapped: ['a.example.com', 'b.example.com'],
      missingScopes: ['DNS: Edit'],
      drift: 3,
    })
    expect(out.map((a) => a.key)).toEqual(['permissions', 'unmapped', 'drift'])
    expect(out[1]).toMatchObject({ count: 2, name: 'a.example.com' })
  })
})
