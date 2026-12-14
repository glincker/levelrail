import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import { analyticsParams, purgeBody } from '../../../queries/cloudflareCache'
import CacheTab from './CacheTab'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const hub: CloudflareHub = {
  connected: true,
  help: { token_url: '', recommended_permissions: [] },
}
const ZONE = 'a'.repeat(32)
const NAME = 'example.com'
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const cache = (on = false) => ({
  zone_id: ZONE,
  cache_level: 'aggressive',
  browser_ttl: 14400,
  development_mode: on
    ? { on: true, expires_at: new Date(Date.now() + 90 * 60_000).toISOString() }
    : { on: false },
  always_online: 'on',
  tiered_cache: 'off',
  recent_purges: [
    {
      at: '2026-12-13T10:00:00Z',
      by: 'ana',
      kind: 'tags',
      count: 3,
      source: 'deploy',
    },
  ],
})
const analytics = {
  series: [
    {
      t: '2026-12-13T10:00:00Z',
      requests: 100,
      cached_requests: 80,
      bytes: 2048,
      cached_bytes: 1024,
      threats: 0,
      status_4xx: 4,
      status_5xx: 1,
    },
  ],
  totals: {
    requests: 100,
    cached_requests: 80,
    bytes: 2048,
    cached_bytes: 1024,
    threats: 0,
    status_4xx: 4,
    status_5xx: 1,
  },
  range: { since: 'a', until: 'b', step: 'hour' },
}
const plan = (kind: string, critical = false) => ({
  plan: { purge: { kind, count: 2, sample: ['one', 'two'], batches: 1 } },
  critical,
  step_up: { required: critical },
})

type Handler = (url: string, init?: RequestInit) => Response | undefined
interface Call {
  m: string
  url: string
  body?: Record<string, unknown>
}

function stub(extra: Handler, grants = { root: true, effective: [] }) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push({
        m: init?.method ?? 'GET',
        url,
        body: init?.body
          ? (JSON.parse(init.body as string) as Record<string, unknown>)
          : undefined,
      })
      const res = extra(url, init)
      if (res) return Promise.resolve(res)
      if (url.includes('/grants/me')) return Promise.resolve(json(grants))
      if (url.endsWith('/cloudflare/zones'))
        return Promise.resolve(
          json({ zones: [{ id: ZONE, name: NAME, settings: {} }] }),
        )
      if (url.includes('/analytics')) return Promise.resolve(json(analytics))
      if (url.endsWith('/cache')) return Promise.resolve(json(cache()))
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

async function openPurge() {
  renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
  const btn = await screen.findByRole('button', { name: 'Purge cache' })
  await waitFor(() => expect((btn as HTMLButtonElement).disabled).toBe(false))
  fireEvent.click(btn)
  return screen.findByRole('button', { name: 'Preview' })
}

describe('cache model', () => {
  it('sends exactly one purge kind', () => {
    expect(purgeBody('urls', ['https://a/'], true)).toEqual({
      urls: ['https://a/'],
      dry_run: true,
    })
    expect(purgeBody('everything', ['x'], false)).toEqual({
      everything: true,
      dry_run: false,
    })
  })

  it('maps ranges to step and window', () => {
    const now = Date.UTC(2026, 11, 14)
    expect(analyticsParams('24h', now).step).toBe('hour')
    expect(analyticsParams('7d', now).step).toBe('day')
    const d = analyticsParams('30d', now)
    expect(d.step).toBe('day')
    expect(new Date(d.until).getTime() - new Date(d.since).getTime()).toBe(
      30 * 86_400_000,
    )
  })
})

describe('CacheTab', () => {
  it('shows settings, recent purges and totals', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    expect(await screen.findByText('aggressive')).toBeTruthy()
    expect(screen.getByText('ana')).toBeTruthy()
    expect(screen.getByText('Deploy')).toBeTruthy()
    expect(await screen.findByText('Cache hit 80%')).toBeTruthy()
  })

  it('maps the range picker to the analytics query', async () => {
    const calls = stub(() => undefined)
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByRole('button', { name: '7 days' }))
    await waitFor(() =>
      expect(
        calls.some(
          (c) => c.url.includes('/analytics') && c.url.includes('step=day'),
        ),
      ).toBe(true),
    )
    expect(
      calls.some(
        (c) => c.url.includes('/analytics') && c.url.includes('step=hour'),
      ),
    ).toBe(true)
  })

  it('toggles development mode', async () => {
    const calls = stub((url, init) =>
      url.endsWith('/cache/development-mode') && init?.method === 'PUT'
        ? json({ plan: { development_mode: { on: true } }, critical: false })
        : undefined,
    )
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    const sw = await screen.findByRole('switch', { name: 'Development mode' })
    await waitFor(() => {
      fireEvent.click(sw)
      expect(calls.some((c) => c.m === 'PUT')).toBe(true)
    })
    await waitFor(() =>
      expect(calls.find((c) => c.m === 'PUT')?.body).toEqual({
        on: true,
        dry_run: false,
      }),
    )
  })

  it('shows the countdown when development mode is on', async () => {
    stub((url) => (url.endsWith('/cache') ? json(cache(true)) : undefined))
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    expect(await screen.findByText(/min left/)).toBeTruthy()
  })

  it('previews a URL purge with one kind and flags a line outside the zone live', async () => {
    const calls = stub((url, init) =>
      url.endsWith('/cache/purge')
        ? json(plan('urls'))
        : (void init, undefined),
    )
    const preview = await openPurge()
    const box = screen.getByLabelText('URLs, one per line')
    fireEvent.change(box, { target: { value: 'https://evil.org/x' } })
    expect(await screen.findByText(/is not on example.com/)).toBeTruthy()
    expect((preview as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(box, {
      target: { value: 'https://www.example.com/a\nhttps://example.com/b' },
    })
    fireEvent.click(preview)
    expect(await screen.findByText('Purge plan')).toBeTruthy()
    const body = calls.find((c) => c.url.endsWith('/cache/purge'))?.body
    expect(body).toEqual({
      urls: ['https://www.example.com/a', 'https://example.com/b'],
      dry_run: true,
    })
  })

  it('shows url_outside_zone inline on the field', async () => {
    stub((url) =>
      url.endsWith('/cache/purge')
        ? json({ error: 'url_outside_zone', message: 'x' }, 400)
        : undefined,
    )
    const preview = await openPurge()
    fireEvent.change(screen.getByLabelText('URLs, one per line'), {
      target: { value: 'https://example.com/a' },
    })
    fireEvent.click(preview)
    expect(
      await screen.findByText('One of these entries is outside the zone.'),
    ).toBeTruthy()
  })

  it('treats everything as critical: typed zone, then step-up', async () => {
    let applies = 0
    stub((url, init) => {
      if (!url.endsWith('/cache/purge')) return undefined
      const body = JSON.parse(init?.body as string) as { dry_run: boolean }
      if (body.dry_run) return json(plan('everything', true))
      applies += 1
      return json({ error: 'step_up_required', message: 'step up' }, 403)
    })
    const preview = await openPurge()
    fireEvent.click(screen.getByRole('button', { name: 'Everything' }))
    fireEvent.click(preview)
    expect(await screen.findByText('Critical')).toBeTruthy()
    const go = screen.getByRole('button', { name: 'Purge now' })
    expect((go as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(screen.getByLabelText('Type example.com to confirm'), {
      target: { value: NAME },
    })
    expect((go as HTMLButtonElement).disabled).toBe(false)
    fireEvent.click(go)
    await waitFor(() => expect(applies).toBeGreaterThanOrEqual(1))
  })

  it('shows a quiet no-access line on missing_grant', async () => {
    stub((url) =>
      url.endsWith('/cache')
        ? json({ error: 'missing_grant', message: 'no' }, 403)
        : undefined,
    )
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    expect(
      await screen.findByText("You do not have access to this zone's cache."),
    ).toBeTruthy()
  })

  it('hides quietly on 501', async () => {
    stub((url) =>
      url.endsWith('/cache') ? json({ error: 'nope' }, 501) : undefined,
    )
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    expect(
      await screen.findByText(
        'Cache controls are not available on this server.',
      ),
    ).toBeTruthy()
  })

  it('disables purge with a reason when the grant is missing', async () => {
    stub(() => undefined, { root: false, effective: [] })
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    const btn = await screen.findByRole('button', { name: 'Purge cache' })
    expect((btn as HTMLButtonElement).disabled).toBe(true)
    expect(btn.getAttribute('title')).toBe('Needs the edge write grant')
  })

  it('falls back to 7 days with totals when the last day is empty, and shows the returned range', async () => {
    const empty = {
      series: [],
      totals: { ...analytics.totals, requests: 0, cached_requests: 0 },
      range: {
        since: '2026-12-07T00:00:00Z',
        until: '2026-12-14T00:00:00Z',
        step: 'day',
      },
    }
    const calls = stub((url) =>
      url.includes('/analytics')
        ? json(url.includes('step=hour') ? empty : { ...empty })
        : undefined,
    )
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    await waitFor(() =>
      expect(
        calls.some(
          (c) => c.url.includes('/analytics') && c.url.includes('step=day'),
        ),
      ).toBe(true),
    )
    expect(await screen.findByText(/Cache hit/)).toBeTruthy()
    expect(await screen.findByText(/Showing/)).toBeTruthy()
  })

  it('hides the purge author when the server blanks it', async () => {
    stub((url) =>
      url.endsWith('/cache')
        ? json({
            ...cache(),
            recent_purges: [
              {
                at: '2026-12-13T10:00:00Z',
                by: '',
                kind: 'tags',
                count: 3,
                source: 'hub',
              },
            ],
          })
        : undefined,
    )
    renderWithQueryI18n(<CacheTab hub={hub} canWrite />)
    expect(await screen.findByText('Hub')).toBeTruthy()
    expect(screen.queryByText('ana')).toBeNull()
  })

  it('shows how many batches finished after a partial purge failure', async () => {
    stub((url, init) =>
      url.endsWith('/cache/purge') && init?.method === 'POST'
        ? (init.body as string).includes('"dry_run":true')
          ? json(plan('urls'))
          : json(
              {
                error: 'cf_error',
                message: 'boom',
                batches_done: 2,
                batches: 5,
              },
              502,
            )
        : undefined,
    )
    const preview = await openPurge()
    fireEvent.change(screen.getByLabelText('URLs, one per line'), {
      target: { value: 'https://example.com/a' },
    })
    fireEvent.click(preview)
    fireEvent.click(await screen.findByRole('button', { name: 'Purge now' }))
    expect(await screen.findByText(/2 of 5 batches done/)).toBeTruthy()
  })
})
