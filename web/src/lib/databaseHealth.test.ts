import { describe, expect, it } from 'vitest'
import { databaseHealth, lastDatabaseChange } from './databaseHealth'
import type { ReconcileCondition } from '../types/deploy'

const cond = (Status: ReconcileCondition['Status']): ReconcileCondition => ({
  Type: 'Ready',
  Status,
  Reason: 'x',
  Message: '',
  LastTransitionTime: '',
})

describe('databaseHealth', () => {
  it('maps provisioning and stopped states', () => {
    expect(databaseHealth({ provision_state: 'pending' }, []).state).toBe(
      'settingUp',
    )
    expect(databaseHealth({ provision_state: 'failed' }, []).state).toBe(
      'attention',
    )
    expect(
      databaseHealth({ suspended: true, sleeping: true }, [cond('False')])
        .state,
    ).toBe('asleep')
    expect(databaseHealth({ suspended: true }, [cond('True')])).toEqual({
      state: 'stopped',
      action: 'start',
    })
  })
  it('reads conditions', () => {
    expect(databaseHealth({}, [cond('True')])).toEqual({
      state: 'healthy',
      action: 'connect',
    })
    expect(databaseHealth({}, [cond('True'), cond('False')]).state).toBe(
      'attention',
    )
    expect(databaseHealth({}, [cond('Unknown')]).state).toBe('settingUp')
    expect(databaseHealth({}, []).state).toBe('unknown')
    expect(databaseHealth({ sleeping: true }, []).state).toBe('asleep')
  })
})

describe('lastDatabaseChange', () => {
  it('picks the newest set transition and ignores unset ones', () => {
    const at = (LastTransitionTime: string) => ({
      ...cond('True'),
      LastTransitionTime,
    })
    expect(lastDatabaseChange([at(''), at('0001-01-01T00:00:00Z')])).toBe(
      undefined,
    )
    expect(
      lastDatabaseChange([
        at('2026-01-01T00:00:00Z'),
        at('2026-02-01T00:00:00Z'),
      ])?.LastTransitionTime,
    ).toBe('2026-02-01T00:00:00Z')
  })
})
