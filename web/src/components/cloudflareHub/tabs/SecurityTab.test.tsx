import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import type { ZoneSecurity } from '../../../queries/cloudflareSecurity'
import { buildPatch } from '../security/securityModel'
import SecurityTab from './SecurityTab'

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
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const live: ZoneSecurity = {
  ssl: 'strict',
  always_https: true,
  hsts: {
    enabled: true,
    max_age: 31_536_000,
    include_subdomains: false,
    preload: false,
  },
  min_tls: '1.2',
  sources: { cloudflare: 'ok' },
}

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
          json({ zones: [{ id: ZONE, name: 'example.com', settings: {} }] }),
        )
      if (url.endsWith('/security')) return Promise.resolve(json(live))
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

const puts = (calls: Call[]) => calls.filter((c) => c.m === 'PUT')

describe('security model', () => {
  it('sends only the fields that differ from the live value', () => {
    const data = live
    expect(buildPatch(data, { ssl: 'strict', min_tls: '1.3' })).toEqual({
      min_tls: '1.3',
    })
  })
})

describe('SecurityTab', () => {
  it('stages an edit, previews a dry run, then applies the same patch', async () => {
    const calls = stub((url, init) =>
      url.endsWith('/security') && init?.method === 'PUT'
        ? json({
            diff: [
              { field: 'min_tls', from: '1.2', to: '1.3', weakens: false },
            ],
            critical: false,
            step_up: { required: false },
          })
        : undefined,
    )
    renderWithQueryI18n(<SecurityTab hub={hub} canWrite />)
    const review = await screen.findByRole('button', { name: 'Review changes' })
    expect((review as HTMLButtonElement).disabled).toBe(true)
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: '1.3' }).hasAttribute('disabled'),
      ).toBe(false),
    )
    fireEvent.click(screen.getByRole('button', { name: '1.3' }))
    expect(screen.getByText('Staged')).toBeTruthy()
    fireEvent.click(review)
    fireEvent.click(await screen.findByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(puts(calls)).toHaveLength(2))
    expect(puts(calls).map((p) => p.body)).toEqual([
      { min_tls: '1.3', dry_run: true },
      { min_tls: '1.3', dry_run: false },
    ])
  })

  it('treats a weakening change as critical and opens step-up before the real call', async () => {
    const calls = stub((url, init) =>
      url.endsWith('/security') && init?.method === 'PUT'
        ? json({
            diff: [
              { field: 'ssl', from: 'strict', to: 'flexible', weakens: true },
            ],
            critical: true,
            step_up: { required: true, reason: 'lower ssl' },
          })
        : undefined,
    )
    renderWithQueryI18n(<SecurityTab hub={hub} canWrite />)
    await screen.findByRole('button', { name: 'Review changes' })
    await waitFor(() =>
      expect(
        screen
          .getByRole('button', { name: 'Flexible' })
          .hasAttribute('disabled'),
      ).toBe(false),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Flexible' }))
    fireEvent.click(screen.getByRole('button', { name: 'Review changes' }))
    expect(await screen.findByText('Weakens')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    expect(await screen.findByText(/lower ssl/)).toBeTruthy()
    expect(puts(calls)).toHaveLength(1)
    expect(puts(calls)[0]?.body?.dry_run).toBe(true)
  })

  it('disables editing with a reason when the grant is missing', async () => {
    stub(() => undefined, { root: false, effective: [] })
    renderWithQueryI18n(<SecurityTab hub={hub} canWrite />)
    const review = await screen.findByRole('button', { name: 'Review changes' })
    expect((review as HTMLButtonElement).disabled).toBe(true)
    expect(review.getAttribute('title')).toBe('Needs the edge write grant')
    expect(
      screen.getByRole('button', { name: '1.3' }).hasAttribute('disabled'),
    ).toBe(true)
  })

  it('shows a quiet no-access line on missing_grant', async () => {
    stub((url) =>
      url.endsWith('/security')
        ? json({ error: 'missing_grant', message: 'no' }, 403)
        : undefined,
    )
    renderWithQueryI18n(<SecurityTab hub={hub} canWrite />)
    expect(
      await screen.findByText(
        "You do not have access to this zone's security settings.",
      ),
    ).toBeTruthy()
  })

  it.each([404, 501])('hides quietly on %i', async (status) => {
    stub((url) =>
      url.endsWith('/security') ? json({ error: 'nope' }, status) : undefined,
    )
    renderWithQueryI18n(<SecurityTab hub={hub} canWrite />)
    expect(
      await screen.findByText(
        'Security settings are not available on this server.',
      ),
    ).toBeTruthy()
  })
})
