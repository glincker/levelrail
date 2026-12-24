import { afterEach, describe, expect, it, vi } from 'vitest'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { canStop, runPreviewBulk } from './previewBulk'

function item(n: number): PreviewEnvironment {
  return {
    app_name: 'shop',
    pr_number: n,
    preview_app_id: `shop-pr-${n}`,
    branch: 'b',
    head_sha: 'abc',
    status: 'active',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    expires_at: '2026-01-08T00:00:00Z',
    stale: false,
    is_fork: false,
  }
}

function reply(status: number, body: unknown) {
  return Promise.resolve({
    ok: status < 300,
    status,
    json: () => Promise.resolve(body),
    text: () => Promise.resolve(JSON.stringify(body)),
  })
}

// POSTs answer in order; every GET returns the given list.
function stub(posts: number[], listed: PreviewEnvironment[]) {
  const sent: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method !== 'POST') {
        return reply(200, { limits: {}, previews: listed })
      }
      sent.push(url)
      const status = posts.shift() ?? 200
      return reply(status, { expires_at: '2026-01-09T00:00:00Z' })
    }),
  )
  return sent
}

const run = (action: 'extend' | 'stop' | 'remove', items: number[]) =>
  runPreviewBulk(
    action,
    items.map(item),
    () => true,
    () => {},
  )

describe('runPreviewBulk', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('stops on 403 and leaves the rest unsent', async () => {
    const sent = stub([200, 403], [])
    const out = await run('extend', [1, 2, 3])
    expect(out.results.map((r) => r.state)).toEqual([
      'done',
      'refused',
      'notSent',
    ])
    expect(out.stopped).toBe('forbidden')
    expect(sent).toHaveLength(2)
  })

  it('reads again after a 500 and never resends or counts a removal', async () => {
    const sent = stub([500, 500, 404], [item(1)])
    const out = await run('remove', [1, 2, 3])
    expect(out.results.map((r) => r.state)).toEqual(['unclear', 'gone', 'gone'])
    expect(sent).toHaveLength(3)
  })

  it('reports a refused stop per preview', async () => {
    stub([409, 200], [])
    const out = await run('stop', [1, 2])
    expect(out.results.map((r) => r.state)).toEqual(['refused', 'done'])
    expect(canStop({ ...item(1), status: 'deploying' })).toBe(false)
    expect(canStop({ ...item(1), stopped: true })).toBe(false)
  })
})
