import { describe, expect, it } from 'vitest'
import { freezeProblem, parseApps } from './deployFreeze'
import type { DeployFreezeInput } from '../queries/deployFreezes'

const base: DeployFreezeInput = {
  name: 'Release',
  kind: 'once',
  starts_at: '2026-12-20T10:00:00.000Z',
  ends_at: '2026-12-21T10:00:00.000Z',
  timezone: 'UTC',
  scope: 'all',
  enabled: true,
}

describe('freezeProblem', () => {
  it('accepts a valid one-time freeze', () => {
    expect(freezeProblem(base)).toBeNull()
  })
  it('rejects an end before the start', () => {
    expect(freezeProblem({ ...base, ends_at: base.starts_at })).toBe('window')
  })
  it('requires weekdays for a weekly freeze', () => {
    const w = { ...base, kind: 'weekly' as const, weekdays: [] }
    expect(freezeProblem(w)).toBe('weekdays')
  })
  it('requires apps when scoped to apps', () => {
    expect(freezeProblem({ ...base, scope: 'apps', apps: [] })).toBe('apps')
    expect(parseApps('a, b  c')).toEqual(['a', 'b', 'c'])
  })
})
