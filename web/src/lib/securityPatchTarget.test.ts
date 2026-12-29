import { describe, expect, it } from 'vitest'
import type { DatabaseUpgrades } from '@/types/databaseUpgrades'
import { securityPatchTarget } from './securityPatchTarget'

const patch = { version: '16.4', kind: 'patch', security: true }
const major = { version: '17.0', kind: 'major', security: true }

const make = (over: Record<string, unknown>, targets: unknown[]) =>
  ({
    blockers: [],
    advice: { targets },
    ...over,
  }) as unknown as DatabaseUpgrades

describe('securityPatchTarget', () => {
  it('takes the security patch and never a major', () => {
    expect(securityPatchTarget(make({}, [major, patch]))).toEqual({
      target: patch,
    })
    expect(securityPatchTarget(make({}, [major]))).toEqual({ skip: 'none' })
  })

  it('skips an active or blocked database with the reason', () => {
    expect(securityPatchTarget(make({ active: {} }, [patch]))).toEqual({
      skip: 'active',
    })
    expect(
      securityPatchTarget(make({ blockers: ['no backup'] }, [patch])),
    ).toEqual({ skip: 'blocked', detail: 'no backup' })
  })
})
