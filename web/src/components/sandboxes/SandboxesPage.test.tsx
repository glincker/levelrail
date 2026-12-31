import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SandboxesPage } from './SandboxesPage'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    params,
  }: {
    children: React.ReactNode
    to: string
    params: { name: string }
  }) => <a href={to.replace('$name', params.name)}>{children}</a>,
}))
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({
    children,
    actions,
  }: {
    children: React.ReactNode
    actions?: React.ReactNode
  }) => (
    <div>
      {actions}
      {children}
    </div>
  ),
}))

function parseBody(init: RequestInit): Record<string, unknown> {
  return typeof init.body === 'string'
    ? (JSON.parse(init.body) as Record<string, unknown>)
    : {}
}

function renderRows(rows: { status: string; apps: string[] }[]) {
  const body = rows.map((row, i) => ({
    id: `sb_${String(i)}`,
    name: `box-${String(i)}`,
    source_app: 'web',
    ref: 'main',
    urls: [],
    expires_at: '2099-01-01T00:00:00Z',
    ...row,
  }))
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SandboxesPage />
    </QueryClientProvider>,
  )
}

function hrefs(name: string): (string | null)[] {
  return screen
    .queryAllByRole('link', { name })
    .map((link) => link.getAttribute('href'))
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SandboxesPage', () => {
  it('extend posts the hours as seconds to the extend endpoint', async () => {
    const calls: { url: string; body?: unknown }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          calls.push({ url, body: parseBody(init) })
          return Promise.resolve(new Response('{}'))
        }
        return Promise.resolve(
          new Response(
            JSON.stringify([
              {
                id: 'sb_1',
                name: 'try-login',
                kind: 'app',
                owner: 'me',
                project_id: 'p',
                environment_id: 'e',
                source_app: 'web',
                ref: 'main',
                apps: ['web'],
                urls: [],
                status: 'ready',
                created_at: '2026-12-15T00:00:00Z',
                expires_at: '2099-01-01T00:00:00Z',
              },
            ]),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SandboxesPage />
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'extend.action' }),
    )
    await user.click(screen.getByRole('button', { name: 'extend.confirm' }))
    await waitFor(() => {
      expect(calls).toHaveLength(1)
    })
    expect(calls[0]).toEqual({
      url: '/api/v1/sandboxes/sb_1/extend',
      body: { ttl_seconds: 3600 },
    })
  })

  it('links ready apps to the app and failed ones to its deploys', async () => {
    renderRows([
      { status: 'ready', apps: ['good'] },
      { status: 'failed', apps: ['bad'] },
    ])
    // The table and card layouts may both render, so compare every match.
    await screen.findAllByRole('link', { name: 'good' })
    expect(new Set(hrefs('good'))).toEqual(new Set(['/apps/good']))
    expect(new Set(hrefs('bad'))).toEqual(new Set(['/apps/bad/deploys']))
  })

  it('folds apps past the third behind a count', async () => {
    renderRows([{ status: 'ready', apps: ['a1', 'a2', 'a3', 'a4', 'a5'] }])
    const [summary] = await screen.findAllByText('+2')
    const details = summary?.closest('details')
    expect(details?.textContent).toContain('a4')
    expect(details?.textContent).toContain('a5')
    expect(details?.textContent).not.toContain('a3')
  })

  it('filters sandboxes by name', async () => {
    renderRows([
      { status: 'ready', apps: [] },
      { status: 'ready', apps: [] },
    ])
    const user = userEvent.setup()
    await user.type(await screen.findByRole('searchbox'), 'BOX-1')
    expect(screen.queryAllByText('box-0')).toEqual([])
    expect(screen.queryAllByText('box-1').length).toBeGreaterThan(0)
    await user.type(screen.getByRole('searchbox'), 'zz')
    expect(screen.getByRole('status').textContent).toBe('filter.noMatch')
  })

  it('shows no app links for an expired sandbox', async () => {
    renderRows([{ status: 'expired', apps: ['gone'] }])
    await screen.findAllByText('box-0')
    expect(hrefs('gone')).toEqual([])
  })

  it('deletes only the failed and expired rows matching the search', async () => {
    const deleted: string[] = []
    const body = ['ready', 'failed', 'expired', 'failed'].map((status, i) => ({
      id: `sb_${String(i)}`,
      name: i === 3 ? 'other' : `box-${String(i)}`,
      source_app: 'web',
      ref: 'main',
      apps: [],
      urls: [],
      expires_at: '2099-01-01T00:00:00Z',
      status,
    }))
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method !== 'DELETE')
          return Promise.resolve(new Response(JSON.stringify(body)))
        deleted.push(url)
        return Promise.resolve(
          new Response(null, { status: url.endsWith('sb_1') ? 500 : 204 }),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SandboxesPage />
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.type(await screen.findByRole('searchbox'), 'box')
    await user.click(screen.getByRole('button', { name: 'bulk.action' }))
    expect(deleted).toEqual([])
    await user.click(screen.getByRole('button', { name: 'bulk.confirm' }))
    await waitFor(() => {
      expect(deleted).toEqual([
        '/api/v1/sandboxes/sb_1',
        '/api/v1/sandboxes/sb_2',
      ])
    })
  })
})
