import { describe, expect, it } from 'vitest'
import { driftQueryOptions } from './drift'

function interval(findings: unknown[]) {
  const every = driftQueryOptions.refetchInterval
  if (typeof every !== 'function') return every
  return every({ state: { data: { findings } } } as unknown as Parameters<
    typeof every
  >[0])
}

describe('driftQueryOptions', () => {
  it('re-checks while a finding is listed, so an applied fix clears', () => {
    expect(interval([{ id: 'a' }])).toBeGreaterThan(0)
    expect(interval([])).toBe(false)
  })
})
