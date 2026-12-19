import { describe, expect, it, vi } from 'vitest'
import { asSlim, createShellLive } from './shellLive'

function bundle(entries: Record<string, unknown>): Response {
  return new Response(JSON.stringify({ entries }), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

function setup(
  opts: { bundleRes?: () => Promise<Response>; online?: boolean } = {},
) {
  let t = 0
  const base = vi.fn((input: RequestInfo | URL) => {
    const url =
      typeof input === 'string'
        ? input
        : input instanceof URL
          ? input.href
          : input.url
    if (url === '/api/v1/shell/live') {
      return opts.bundleRes
        ? opts.bundleRes()
        : Promise.resolve(
            bundle({
              '/api/v1/changelog': { status: 200, body: { entries: [1] } },
              '/api/v1/nodes': { status: 200, body: [], total_count: '7' },
              '/api/v1/auth/passkeys': { status: 404, body: { error: 'off' } },
            }),
          )
    }
    return Promise.resolve(new Response('"direct"'))
  })
  const live = createShellLive({
    base,
    windowMs: 1000,
    online: () => opts.online ?? true,
    now: () => t,
  })
  return { base, live, advance: (ms: number) => (t += ms) }
}

const direct = (base: ReturnType<typeof vi.fn>, url: string) =>
  base.mock.calls.filter((c) => c[0] === url).length

describe('shellLive', () => {
  it('serves listed GETs from one bundle, each entry once', async () => {
    const { base, live } = setup()
    const [a, b, c] = await Promise.all([
      live.fetch('/api/v1/changelog'),
      live.fetch('/api/v1/nodes'),
      live.fetch('/api/v1/auth/passkeys'),
    ])
    expect(await a.json()).toEqual({ entries: [1] })
    expect(b.headers.get('X-Total-Count')).toBe('7')
    expect(c.status).toBe(404)
    expect(direct(base, '/api/v1/shell/live')).toBe(1)
    expect(base).toHaveBeenCalledTimes(1)
    await live.fetch('/api/v1/changelog')
    expect(direct(base, '/api/v1/changelog')).toBe(1)
  })

  it('passes unlisted, omitted, non-GET and expired calls through', async () => {
    const { base, live, advance } = setup()
    await live.fetch('/api/v1/apps/web')
    expect(direct(base, '/api/v1/apps/web')).toBe(1)
    expect(direct(base, '/api/v1/shell/live')).toBe(0)
    await live.fetch('/api/v1/users')
    expect(direct(base, '/api/v1/users')).toBe(1)
    advance(2000)
    await live.fetch('/api/v1/nodes')
    expect(direct(base, '/api/v1/nodes')).toBe(1)
    expect(direct(base, '/api/v1/shell/live')).toBe(1)
  })

  it('drops held entries on any write and on reset', async () => {
    const { base, live } = setup()
    await live.fetch('/api/v1/users')
    await live.fetch('/api/v1/inbox/read', { method: 'POST' })
    await live.fetch('/api/v1/changelog')
    expect(direct(base, '/api/v1/changelog')).toBe(1)
    live.reset()
    await live.fetch('/api/v1/nodes')
    expect(direct(base, '/api/v1/nodes')).toBe(1)
  })

  it('falls back to the real call when the bundle fails or the browser is offline', async () => {
    const failed = setup({ bundleRes: () => Promise.reject(new Error('down')) })
    const res = await failed.live.fetch('/api/v1/changelog')
    expect(await res.json()).toBe('direct')
    const offline = setup({ online: false })
    await offline.live.fetch('/api/v1/changelog')
    expect(direct(offline.base, '/api/v1/shell/live')).toBe(0)
    expect(direct(offline.base, '/api/v1/changelog')).toBe(1)
  })

  it('hands the slim doctor entry only to callers that ask for it', async () => {
    const { base, live } = setup({
      bundleRes: () =>
        Promise.resolve(
          bundle({
            '/api/v1/system/doctor': {
              status: 200,
              body: { ok: false, checks: [] },
            },
          }),
        ),
    })
    const full = await live.fetch('/api/v1/system/doctor')
    expect(await full.text()).toBe('"direct"')
    const slim = await asSlim(() => live.fetch('/api/v1/system/doctor'))
    expect(await slim.json()).toEqual({ ok: false, checks: [] })
    expect(direct(base, '/api/v1/system/doctor')).toBe(1)
  })
})
