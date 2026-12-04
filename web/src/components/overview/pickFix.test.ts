import { describe, expect, it } from 'vitest'
import { summarizeAppStatus } from '../../lib/appStatus'
import type { ReconcileCondition } from '../../types/deploy'
import { pickFix } from './pickFix'

const cond = (Status: string, Reason: string) =>
  ({ Type: 'Ready', Status, Reason }) as ReconcileCondition

describe('pickFix', () => {
  it('offers one fix by cause and none when nothing failed', () => {
    const base = { suspended: false, conditions: [cond('False', 'X')] }
    expect(pickFix(base)).toBe('health')
    expect(
      pickFix({ ...base, conditions: [cond('False', 'NodeOffline')] }),
    ).toBe('node')
    expect(pickFix({ ...base, latest: { status: 'failed' } as never })).toBe(
      'deployLog',
    )
    expect(pickFix({ ...base, suspended: true })).toBeNull()
    expect(pickFix({ ...base, conditions: [] })).toBeNull()
  })

  it('never calls an app with only unknown conditions healthy', () => {
    expect(summarizeAppStatus([cond('Unknown', 'Disabled')]).label).toBe(
      'No status yet',
    )
  })
})
