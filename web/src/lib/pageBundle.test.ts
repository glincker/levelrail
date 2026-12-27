import { describe, expect, it, vi } from 'vitest'
import { createPageBundle, pageFor } from './pageBundle'

function setup(pathname: string) {
  const calls: string[] = []
  const base = vi.fn((input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : ''
    calls.push(url)
    if (url.endsWith('/bundle')) {
      return Promise.resolve(
        new Response(
          JSON.stringify({
            entries: {
              '/api/v1/apps/web/status': { status: 200, body: { ok: 1 } },
              '/api/v1/tags': { status: 200, body: [] },
            },
          }),
          { status: 200 },
        ),
      )
    }
    return Promise.resolve(new Response('{"net":1}', { status: 200 }))
  }) as unknown as typeof fetch
  const page = createPageBundle({
    base,
    pathname: () => pathname,
    online: () => true,
  })
  return { page, calls }
}

describe('pageBundle', () => {
  it('picks a bundle only for the overview, logs and home pages', () => {
    expect(pageFor('/apps/web/overview')?.url).toBe('/api/v1/apps/web/bundle')
    expect(pageFor('/')?.url).toBe('/api/v1/home/bundle')
    expect(pageFor('/apps/web/logs')?.url).toBe(
      '/api/v1/apps/web/bundle?view=logs',
    )
    expect(pageFor('/apps/web/metrics')).toBeNull()
  })

  it('serves a bundled read once and passes everything else through', async () => {
    const { page, calls } = setup('/apps/web/overview')
    const a = await page.fetch('/api/v1/apps/web/status')
    expect(await a.json()).toEqual({ ok: 1 })
    const b = await page.fetch('/api/v1/apps/web/status')
    expect(await b.json()).toEqual({ net: 1 })
    await page.fetch('/api/v1/apps/web/metrics?metric=cpu_percent')
    expect(calls.filter((c) => c.endsWith('/bundle'))).toHaveLength(1)
    expect(calls).toContain('/api/v1/apps/web/metrics?metric=cpu_percent')
  })

  it('drops held entries after a write', async () => {
    const { page, calls } = setup('/apps/web/overview')
    await page.fetch('/api/v1/apps/web/status')
    await page.fetch('/api/v1/apps/web/x', { method: 'POST' })
    const r = await page.fetch('/api/v1/tags')
    expect(await r.json()).toEqual({ net: 1 })
    expect(calls.filter((c) => c.endsWith('/bundle'))).toHaveLength(1)
  })

  it('does nothing off the bundled pages', async () => {
    const { page, calls } = setup('/apps/web/metrics')
    await page.fetch('/api/v1/apps/web/status')
    expect(calls).toEqual(['/api/v1/apps/web/status'])
  })

  it('keeps the reads the log stream waits for out of the logs bundle', async () => {
    const { page, calls } = setup('/apps/web/logs')
    const gating = [
      '/api/v1/apps/web',
      '/api/v1/apps/web/deploys',
      '/api/v1/apps/web/deploy-attempts',
    ]
    for (const path of gating) await page.fetch(path)
    expect(calls).toEqual(gating)
    await page.fetch('/api/v1/apps/web/network')
    expect(calls[gating.length]).toBe('/api/v1/apps/web/bundle?view=logs')
  })

  it('falls back when the bundle fails', async () => {
    const base = vi.fn((input: RequestInfo | URL) =>
      Promise.resolve(
        typeof input === 'string' && input.endsWith('/bundle')
          ? new Response('x', { status: 500 })
          : new Response('{"net":1}'),
      ),
    ) as unknown as typeof fetch
    const page = createPageBundle({
      base,
      pathname: () => '/',
      online: () => true,
    })
    const r = await page.fetch('/api/v1/tags')
    expect(r.status).toBe(200)
  })
})
