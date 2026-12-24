import { describe, expect, it } from 'vitest'
import type { RecoveryItem } from '../../lib/outageRecovery'
import { initialRun, isPicked, runReducer } from './runState'

const item: RecoveryItem = {
  kind: 'webhook',
  id: 'w1',
  name: 'webhook: x',
  status: 'dead',
  failed_at: '2026-01-01T00:00:00Z',
  failure: '',
  failures: 1,
  can_rerun: true,
  side_effects: ['sends_call'],
}

describe('runReducer', () => {
  it('keeps a row with an unclear result locked after a reset', () => {
    const after = runReducer(
      runReducer(initialRun, {
        type: 'result',
        key: 'webhook:w1',
        result: { state: 'unclear' },
      }),
      { type: 'reset' },
    )
    expect(isPicked(initialRun, item)).toBe(true)
    expect(isPicked(after, item)).toBe(false)
  })

  it('offers a refused row again', () => {
    const after = runReducer(initialRun, {
      type: 'result',
      key: 'webhook:w1',
      result: { state: 'refused' },
    })
    expect(isPicked(after, item)).toBe(true)
  })
})
