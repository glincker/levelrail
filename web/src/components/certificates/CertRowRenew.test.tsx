import { describe, expect, it } from 'vitest'
import type { AcmeFailure } from '../../queries/domainCheck'
import { renewOutcome } from '../../lib/certExpiry'

const failure = (at: string): AcmeFailure => ({
  error: 'x',
  renewal: true,
  at,
  reason: 'dns',
  action: 'fix_dns',
})
const T = Date.parse('2026-12-18T10:00:00Z')

describe('renewOutcome', () => {
  it('is idle until asked, then waits', () => {
    expect(renewOutcome(null, 'a', 'a', undefined).kind).toBe('idle')
    expect(
      renewOutcome(T, '2026-12-20T00:00:00Z', '2026-12-20T00:00:00Z', undefined)
        .kind,
    ).toBe('waiting')
  })

  it('reports renewed once the expiry moves later', () => {
    expect(
      renewOutcome(
        T,
        '2026-12-20T00:00:00Z',
        '2027-03-20T00:00:00Z',
        undefined,
      ),
    ).toEqual({ kind: 'renewed', until: '2027-03-20T00:00:00Z' })
  })

  it('shows only a failure newer than the request', () => {
    const old = failure('2026-12-18T09:00:00Z')
    const fresh = failure('2026-12-18T10:00:05Z')
    expect(renewOutcome(T, 'a', 'a', old).kind).toBe('waiting')
    expect(renewOutcome(T, 'a', 'a', fresh).kind).toBe('failed')
  })
})
