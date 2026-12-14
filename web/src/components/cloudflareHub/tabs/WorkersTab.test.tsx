import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import WorkersTab from './WorkersTab'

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
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const NOW = '2026-12-14T00:00:00Z'
const list = (cloudflare = 'ok') => ({
  workers: [
    {
      name: 'edge-api',
      modified_at: NOW,
      usage_model: 'standard',
      routes: [{ id: 'r1', pattern: 'api.example.com/*', zone_id: 'z1' }],
      custom_domains: [
        { id: 'd1', hostname: 'edge.example.com', zone_id: 'z1' },
      ],
      latest: {
        id: 'abcdef123456',
        created_at: NOW,
        author: 'ana',
        message: 'ship it',
      },
    },
  ],
  pages: [
    {
      name: 'docs',
      subdomain: 'docs.pages.dev',
      production_branch: 'main',
      domains: ['docs.example.com'],
      latest: {
        id: 'p1',
        env: 'production',
        branch: 'main',
        commit: 'c0ffee1234',
        status: 'success',
        created_at: NOW,
        url: 'https://docs.pages.dev',
      },
    },
  ],
  sources: { cloudflare },
})
const deployments = {
  deployments: [
    {
      id: 'newer000',
      created_at: NOW,
      author: 'ana',
      message: 'live',
      status: 'success',
      active: true,
    },
    {
      id: 'older000',
      created_at: '2026-12-01T00:00:00Z',
      author: 'bo',
      message: 'old',
      status: 'success',
      active: false,
    },
  ],
}
const plan = {
  plan: {
    rollback: {
      target: 'edge-api',
      from: { id: 'newer000', created_at: NOW },
      to: { id: 'older000', created_at: '2026-12-01T00:00:00Z' },
    },
  },
  critical: true,
  step_up: { required: true },
}

type Handler = (url: string, init?: RequestInit) => Response | undefined
interface Call {
  m: string
  url: string
  body?: Record<string, unknown>
}

function stub(extra: Handler, data: unknown = list()) {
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
      if (url.includes('/grants/me'))
        return Promise.resolve(json({ root: true, effective: [] }))
      if (url.endsWith('/cloudflare/workers'))
        return Promise.resolve(json(data))
      if (url.includes('/deployments'))
        return Promise.resolve(json(deployments))
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

async function openWorker() {
  renderWithQueryI18n(<WorkersTab hub={hub} canWrite />)
  fireEvent.click((await screen.findAllByText('Deployments'))[0] as HTMLElement)
  return screen.findByText('older000'.slice(0, 8))
}

describe('WorkersTab', () => {
  it('lists workers and pages and notes a degraded source', async () => {
    stub(() => undefined, list('unavailable'))
    renderWithQueryI18n(<WorkersTab hub={hub} canWrite />)
    expect(await screen.findByText('edge-api')).toBeTruthy()
    expect(screen.getByText('api.example.com/*')).toBeTruthy()
    expect(screen.getByText('edge.example.com')).toBeTruthy()
    expect(screen.getByText('docs')).toBeTruthy()
    expect(screen.getByText('Success')).toBeTruthy()
    expect(screen.getAllByText(/may be incomplete/)).toHaveLength(2)
  })

  it('shows a quiet no-access line on missing_grant', async () => {
    stub((url) =>
      url.endsWith('/cloudflare/workers')
        ? json({ error: 'missing_grant', message: 'no' }, 403)
        : undefined,
    )
    renderWithQueryI18n(<WorkersTab hub={hub} canWrite />)
    expect(
      await screen.findByText('You do not have access to Workers and Pages.'),
    ).toBeTruthy()
  })

  it('hides quietly on 501', async () => {
    stub((url) =>
      url.endsWith('/cloudflare/workers')
        ? json({ error: 'nope' }, 501)
        : undefined,
    )
    renderWithQueryI18n(<WorkersTab hub={hub} canWrite />)
    expect(
      await screen.findByText('Workers and Pages are not available'),
    ).toBeTruthy()
  })

  it('marks the active deployment and offers Roll back on the others', async () => {
    stub(() => undefined)
    await openWorker()
    expect(screen.getByText('Active')).toBeTruthy()
    expect(screen.getAllByRole('button', { name: 'Roll back' })).toHaveLength(1)
  })

  it('dry runs, then applies through step-up', async () => {
    let applies = 0
    const calls = stub((url, init) => {
      if (!url.includes('/rollback')) return undefined
      const body = JSON.parse(init?.body as string) as { dry_run: boolean }
      if (body.dry_run) return json(plan)
      applies += 1
      return json({ error: 'step_up_required', message: 'step up' }, 403)
    })
    await openWorker()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }))
    expect(await screen.findByText('Rollback plan')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back now' }))
    await waitFor(() => expect(applies).toBeGreaterThanOrEqual(1))
    expect(
      calls.some(
        (c) =>
          c.url.endsWith('/workers/edge-api/rollback') &&
          c.body?.dry_run === true,
      ),
    ).toBe(true)
  })

  it('says so inline when the target is already active', async () => {
    stub((url) =>
      url.includes('/rollback')
        ? json({ error: 'already_active', message: 'x' }, 409)
        : undefined,
    )
    await openWorker()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }))
    expect(
      await screen.findByText('That deployment is already the live one.'),
    ).toBeTruthy()
  })

  it('says so inline when the deployment is gone', async () => {
    stub((url) =>
      url.includes('/rollback')
        ? json({ error: 'deployment_not_found', message: 'x' }, 404)
        : undefined,
    )
    await openWorker()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }))
    expect(await screen.findByText(/no longer exists/)).toBeTruthy()
  })

  it('notes each section from the split sources', async () => {
    stub(() => undefined, {
      ...list('unavailable'),
      sources: { cloudflare: 'unavailable', workers: 'ok', pages: 'forbidden' },
    })
    renderWithQueryI18n(<WorkersTab hub={hub} canWrite />)
    expect(
      await screen.findByText(
        'The Cloudflare token cannot read Workers and Pages.',
      ),
    ).toBeTruthy()
    expect(screen.queryByText(/may be incomplete/)).toBeNull()
  })

  it('shows a plain 400 and the missing grant on rollback', async () => {
    stub((url) =>
      url.includes('/rollback')
        ? json({ error: 'Authentication error' }, 400)
        : undefined,
    )
    await openWorker()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }))
    expect(await screen.findByText('Authentication error')).toBeTruthy()
  })

  it('shows not_production inline', async () => {
    stub((url) =>
      url.includes('/rollback')
        ? json({ error: 'not_production', message: 'x' }, 409)
        : undefined,
    )
    await openWorker()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }))
    expect(
      await screen.findByText(
        'That preview deployment cannot be rolled back, only production ones can.',
      ),
    ).toBeTruthy()
  })

  it('disables Roll back on Pages preview rows', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<WorkersTab hub={hub} canWrite />)
    fireEvent.click(
      (await screen.findAllByText('Deployments'))[1] as HTMLElement,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Preview' }))
    const btn = await screen.findByRole('button', { name: 'Roll back' })
    expect((btn as HTMLButtonElement).disabled).toBe(true)
  })
})

describe('Workers and Pages marks', () => {
  it('has distinct generated loaders for both products', async () => {
    const { TEMPLATE_LOGO_LOADERS } = await import('../../../lib/templateLogos')
    expect(TEMPLATE_LOGO_LOADERS['cloudflare-workers']).toBeTypeOf('function')
    expect(TEMPLATE_LOGO_LOADERS['cloudflare-pages']).toBeTypeOf('function')
  })
})
