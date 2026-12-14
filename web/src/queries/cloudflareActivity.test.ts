import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  activityParams,
  exportActivity,
  isRangeInverted,
  normalizeActivityItem,
} from './cloudflareActivity'

const base = {
  id: 'a1',
  at: '2026-12-14T10:00:00Z',
  action: 'dns.update',
  target: 'example.com',
}

describe('normalizeActivityItem', () => {
  it('reads the contract shape (by, result)', () => {
    const item = normalizeActivityItem({ ...base, by: 'ana', result: 'failed' })
    expect(item.actor.name).toBe('ana')
    expect(item.status).toBe('failed')
  })
})

describe('export truncation', () => {
  afterEach(() => vi.unstubAllGlobals())
  const run = async (headers: Record<string, string>) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response('a,b', { status: 200, headers })),
      ),
    )
    return exportActivity({ areas: [], actor: '' }, 'csv')
  }

  it('is truncated only when the flag is present', async () => {
    expect((await run({ 'X-Levelrail-Truncated': 'true' })).truncated).toBe(
      true,
    )
    expect((await run({})).truncated).toBe(false)
  })
})

describe('filter validation', () => {
  it('flags an inverted range and strips control characters', () => {
    expect(
      isRangeInverted({
        since: '2026-12-02T00:00:00Z',
        until: '2026-12-01T00:00:00Z',
      }),
    ).toBe(true)
    expect(isRangeInverted({ since: '2026-12-01T00:00:00Z' })).toBe(false)
    const p = activityParams({ areas: [], actor: '', by: 'a\u0007n\na' })
    expect(p.get('by')).toBe('ana')
  })
})
