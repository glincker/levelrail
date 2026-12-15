import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderHook } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { createTestQueryClient } from '../../../test/testQueryClient'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import {
  canDo,
  useCloudflareCan,
  type GrantsMe,
} from '../../../queries/cloudflareGrants'
import GrantsTab from './GrantsTab'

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

const soon = new Date(Date.now() + 2 * 86_400_000).toISOString()
const list = {
  grants: [
    {
      id: 'g1',
      team_id: 't1',
      team_name: 'Platform',
      scope: 'zone:z1/area:dns',
      actions: ['cloudflare.view', 'cloudflare.dns.write'],
      expires_at: soon,
      created_by: 'root',
      created_at: '2026-12-01T00:00:00Z',
    },
  ],
  actions: [
    { name: 'cloudflare.view', tier: 'read', areas: [] },
    { name: 'cloudflare.dns.write', tier: 'write', areas: ['dns'] },
    { name: 'cloudflare.edge.write', tier: 'write:sensitive', areas: ['edge'] },
  ],
  never_grantable: ['cloudflare.tokens.manage', 'cloudflare.registrar'],
}
const zone = {
  id: 'z1',
  name: 'example.com',
  status: 'active',
  plan: 'Free',
  nameservers: [],
  settings: {},
}
const teams = [
  {
    id: 't1',
    name: 'Platform',
    default: false,
    role: 'owner',
    member_count: 2,
    created_at: '',
  },
  {
    id: 't2',
    name: 'Support',
    default: false,
    role: 'owner',
    member_count: 1,
    created_at: '',
  },
]

type Handler = (url: string, init?: RequestInit) => Response | undefined

function stub(extra: Handler = () => undefined) {
  const calls: { key: string; body?: Record<string, unknown> }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push({
        key: `${init?.method ?? 'GET'} ${url}`,
        body: init?.body
          ? (JSON.parse(init.body as string) as Record<string, unknown>)
          : undefined,
      })
      const res = extra(url, init)
      if (res) return Promise.resolve(res)
      if (url.includes('/grants/me')) {
        return Promise.resolve(json({ root: true, effective: [] }))
      }
      if (url.includes('/grants')) return Promise.resolve(json(list))
      if (url.includes('/zones'))
        return Promise.resolve(json({ zones: [zone] }))
      if (url.includes('/api/v1/teams')) return Promise.resolve(json(teams))
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

describe('GrantsTab', () => {
  it('lists grants by team with plain scope, tier words, expiry warning and locked chips', async () => {
    stub()
    renderWithQueryI18n(<GrantsTab hub={hub} canWrite />)
    expect(await screen.findByText('DNS in zone example.com')).toBeTruthy()
    expect(screen.getByRole('region', { name: 'Platform' })).toBeTruthy()
    expect(screen.getByText('Change DNS')).toBeTruthy()
    expect(screen.getAllByText('Write').length).toBeGreaterThan(0)
    expect(screen.getByText(/Expires in 2 days/)).toBeTruthy()
    expect(screen.getByText('Manage the token')).toBeTruthy()
    expect(screen.getByText('Registrar')).toBeTruthy()
  })

  it('hides quietly when the routes are absent', async () => {
    stub((url) =>
      url.includes('/grants') && !url.includes('/me')
        ? json({ error: 'not found' }, 404)
        : undefined,
    )
    const { container } = renderWithQueryI18n(<GrantsTab hub={hub} canWrite />)
    await waitFor(() => expect(container.textContent).toBe(''))
  })

  it('previews with a dry run, then applies', async () => {
    const calls = stub((_url, init) => {
      if (init?.method !== 'POST') return undefined
      const body = JSON.parse(init.body as string) as { dry_run: boolean }
      return body.dry_run
        ? json({
            plan: { create: { ...list.grants[0], id: undefined } },
            applied: false,
          })
        : json({ grant: list.grants[0] }, 201)
    })
    renderWithQueryI18n(<GrantsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Add grant'))
    fireEvent.click(await screen.findByRole('button', { name: 'DNS editor' }))
    await screen.findByRole('option', { name: 'Support' })
    fireEvent.click(screen.getByText('Preview'))
    expect(await screen.findByText('What will be created')).toBeTruthy()
    fireEvent.click(screen.getByText('Apply grant'))
    await waitFor(() =>
      expect(calls.filter((c) => c.key.startsWith('POST')).length).toBe(2),
    )
    const posts = calls.filter((c) => c.key.startsWith('POST'))
    expect(posts[0]?.body?.dry_run).toBe(true)
    expect(posts[1]?.body?.dry_run).toBe(false)
    expect(posts[1]?.body?.actions).toEqual([
      'cloudflare.view',
      'cloudflare.dns.write',
    ])
    expect(posts[1]?.body?.scope).toBe('zone:z1/area:dns')
  })

  it('explains no_escalation on preview', async () => {
    stub((_url, init) =>
      init?.method === 'POST'
        ? json({ error: 'no_escalation', message: 'nope' }, 403)
        : undefined,
    )
    renderWithQueryI18n(<GrantsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Add grant'))
    fireEvent.click(await screen.findByRole('button', { name: 'Viewer' }))
    await screen.findByRole('option', { name: 'Support' })
    fireEvent.click(screen.getByText('Preview'))
    expect(
      await screen.findByText('You can only grant actions you hold yourself.'),
    ).toBeTruthy()
  })

  it('offers the existing grant on grant_exists', async () => {
    stub((_url, init) =>
      init?.method === 'POST'
        ? json({ error: 'grant_exists', message: 'exists' }, 409)
        : undefined,
    )
    renderWithQueryI18n(<GrantsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Add grant'))
    fireEvent.click(await screen.findByRole('button', { name: 'DNS editor' }))
    await screen.findByRole('option', { name: 'Support' })
    fireEvent.click(screen.getByText('Preview'))
    fireEvent.click(await screen.findByText('Open the existing grant'))
    expect(await screen.findByText('Edit grant')).toBeTruthy()
  })
})

describe('useCloudflareCan', () => {
  const me: GrantsMe = {
    root: false,
    effective: [{ scope: 'zone:z1', actions: ['cloudflare.dns.write'] }],
  }

  it('matches actions by scope containment and fails closed', () => {
    expect(canDo(me, 'cloudflare.dns.write', 'zone:z1/area:dns')).toBe(true)
    expect(canDo(me, 'cloudflare.dns.write', 'zone:z2/area:dns')).toBe(false)
    expect(canDo(me, 'cloudflare.edge.write', 'zone:z1')).toBe(false)
    expect(canDo({ root: true, effective: [] }, 'anything')).toBe(true)
    expect(canDo(undefined, 'cloudflare.view')).toBe(false)
  })

  it('reads /grants/me through the hook', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json(me))),
    )
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={createTestQueryClient()}>
        {children}
      </QueryClientProvider>
    )
    const { result } = renderHook(
      () => useCloudflareCan('cloudflare.dns.write', 'zone:z1'),
      { wrapper },
    )
    expect(result.current).toBe(false)
    await waitFor(() => expect(result.current).toBe(true))
  })
})
