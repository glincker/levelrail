import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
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

  describe('apply path', () => {
    const plan = (weakens: boolean) =>
      json({
        diff: [
          weakens
            ? { field: 'ssl', from: 'strict', to: 'flexible', weakens: true }
            : { field: 'min_tls', from: '1.2', to: '1.3', weakens: false },
        ],
        critical: weakens,
        step_up: weakens ? { required: true } : { required: false },
      })
    const isPut = (url: string, init?: RequestInit) =>
      url.endsWith('/security') && init?.method === 'PUT'
    const isReal = (init?: RequestInit) =>
      (JSON.parse(init?.body as string) as { dry_run: boolean }).dry_run ===
      false
    const realPuts = (calls: Call[]) =>
      puts(calls).filter((c) => c.body?.dry_run === false)

    async function openReview(choice: string) {
      renderWithQueryI18n(<SecurityTab hub={hub} canWrite />)
      await waitFor(() =>
        expect(
          screen.getByRole('button', { name: choice }).hasAttribute('disabled'),
        ).toBe(false),
      )
      fireEvent.click(screen.getByRole('button', { name: choice }))
      fireEvent.click(screen.getByRole('button', { name: 'Review changes' }))
      return screen.findByRole('button', { name: 'Apply' })
    }

    it('holds the real PUT until step-up completes for a weakening change', async () => {
      const calls = stub((url, init) => {
        if (url === '/api/v1/auth/step-up')
          return init?.method === 'POST'
            ? json({ method: 'password' })
            : json({
                methods: ['password'],
                code_required: false,
                policy: 'step_up',
                grant_ttl_seconds: 300,
                hide_after_seconds: 30,
              })
        if (!isPut(url, init)) return undefined
        return isReal(init) ? json({}) : plan(true)
      })
      const apply = await openReview('Flexible')
      fireEvent.click(apply)
      const dialog = await screen.findByRole('dialog', {
        name: /confirm it.s you/i,
      })
      expect(realPuts(calls)).toHaveLength(0)
      fireEvent.change(await within(dialog).findByLabelText('Password'), {
        target: { value: 'pw' },
      })
      fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))
      await waitFor(() => expect(realPuts(calls)).toHaveLength(1))
    })

    it('applies a non-weakening change without opening step-up', async () => {
      const calls = stub((url, init) => {
        if (!isPut(url, init)) return undefined
        return isReal(init) ? json({}) : plan(false)
      })
      fireEvent.click(await openReview('1.3'))
      await waitFor(() => expect(realPuts(calls)).toHaveLength(1))
      expect(screen.queryByText(/confirm it.s you/i)).toBeNull()
    })

    it('shows a quiet message inline on missing_grant', async () => {
      stub((url, init) => {
        if (!isPut(url, init)) return undefined
        return isReal(init)
          ? json({ error: 'missing_grant', message: 'no' }, 403)
          : plan(false)
      })
      fireEvent.click(await openReview('1.3'))
      const alert = await screen.findByRole('alert')
      expect(alert.textContent).not.toBe('')
      expect(alert.textContent).not.toContain('missing_grant')
    })

    it('shows the server message inline on a 400', async () => {
      stub((url, init) => {
        if (!isPut(url, init)) return undefined
        return isReal(init)
          ? json(
              { error: 'invalid', message: 'min_tls 1.3 is not allowed' },
              400,
            )
          : plan(false)
      })
      fireEvent.click(await openReview('1.3'))
      expect((await screen.findByRole('alert')).textContent).toBe(
        'min_tls 1.3 is not allowed',
      )
    })

    it('stays busy and blocks a second submit until the call settles', async () => {
      let release: (r: Response) => void = () => undefined
      const calls = stub((url, init) => {
        if (!isPut(url, init)) return undefined
        if (!isReal(init)) return plan(false)
        return new Promise<Response>((r) => {
          release = r
        }) as unknown as Response
      })
      const apply = await openReview('1.3')
      fireEvent.click(apply)
      await waitFor(() =>
        expect((apply as HTMLButtonElement).disabled).toBe(true),
      )
      fireEvent.click(apply)
      expect(realPuts(calls)).toHaveLength(1)
      release(json({}))
      await waitFor(() =>
        expect(screen.queryByRole('button', { name: 'Apply' })).toBeNull(),
      )
    })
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
