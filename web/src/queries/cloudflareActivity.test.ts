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
  const run = async (body: string, format: 'csv' | 'ndjson') => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(body, { status: 200 }))),
    )
    return exportActivity({ areas: [], actor: '' }, format)
  }

  it.each(['row_cap', 'scan_cap'] as const)('reads %s in ndjson', async (r) => {
    const out = await run(
      `{"id":"a"}\n{"truncated":true,"reason":"${r}"}\n`,
      'ndjson',
    )
    expect(out.reason).toBe(r)
    expect(out.truncated).toBe(true)
    expect(await out.blob.text()).toContain('"truncated":true')
  })

  it.each(['row_cap', 'scan_cap'] as const)('reads %s in csv', async (r) => {
    const out = await run(`id,action\na,dns\n"# truncated",${r}\n`, 'csv')
    expect(out.reason).toBe(r)
  })

  it('is not truncated without a marker', async () => {
    expect((await run('{"id":"a"}\n', 'ndjson')).truncated).toBe(false)
    expect((await run('id,action\na,dns\n', 'csv')).truncated).toBe(false)
  })

  it('ignores a quoted data cell that only looks like the marker', async () => {
    const out = await run('id,action\n"\'# truncated",row_cap\n', 'csv')
    expect(out.truncated).toBe(false)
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
