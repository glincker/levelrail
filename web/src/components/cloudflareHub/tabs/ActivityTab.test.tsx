import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import { activityParams } from '../../../queries/cloudflareActivity'
import ActivityTab from './ActivityTab'

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState(null, '', '/')
})

const hub: CloudflareHub = {
  connected: true,
  help: { token_url: '', recommended_permissions: [] },
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const item = {
  id: 'a_1',
  at: '2026-12-01T10:00:00Z',
  area: 'dns',
  action: 'cloudflare.dns.update',
  actor: { name: 'alice', kind: 'session' },
  target: 'app.example.com',
  status: 'ok',
  summary: 'TTL changed',
  source: 'levelrail',
}

interface StubOpts {
  cloudflare?: string
  root?: boolean
  saved?: { id: string; name: string; query: object }[]
  settings?: Record<string, number>
}

function stub(items: unknown[], opts: StubOpts | string = {}) {
  const o: StubOpts = typeof opts === 'string' ? { cloudflare: opts } : opts
  const cloudflare = o.cloudflare ?? 'ok'
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      if (url.includes('/grants/me'))
        return Promise.resolve(json({ root: o.root ?? false, effective: [] }))
      if (url.includes('/cloudflare/zones'))
        return Promise.resolve(
          json({ zones: [{ id: 'z1', name: 'example.com' }] }),
        )
      if (url.includes('/activity/filters')) {
        if (init?.method === 'POST')
          return Promise.resolve(json({ id: 'n', name: 'x', query: {} }))
        return Promise.resolve(json({ items: o.saved ?? [] }))
      }
      if (url.includes('/settings/runtime'))
        return Promise.resolve(
          json({
            settings: Object.entries(o.settings ?? {}).map(([key, value]) => ({
              key,
              value,
            })),
          }),
        )
      if (url.includes('/activity/export'))
        return Promise.resolve(new Response('a,b', { status: 200 }))
      if (url.includes('/activity/a_1'))
        return Promise.resolve(
          json({
            item,
            detail: {
              method: 'PATCH',
              before: { ttl: 300 },
              after: { ttl: 60 },
            },
          }),
        )
      return Promise.resolve(
        json({
          items,
          next_cursor: '',
          sources: { levelrail: 'ok', cloudflare },
        }),
      )
    }),
  )
  return calls
}

const renderTab = (onSelectTab = vi.fn()) =>
  renderWithQueryI18n(
    <ActivityTab hub={hub} canWrite onSelectTab={onSelectTab} />,
  )

describe('ActivityTab', () => {
  it('maps filters to the activity query', () => {
    const p = activityParams(
      {
        areas: ['dns', 'tunnels'],
        actor: ' bob ',
        since: 'S',
        localOnly: true,
      },
      'cur',
      50,
    )
    expect(p.get('area')).toBe('dns,tunnels')
    expect(p.get('actor')).toBe('bob')
    expect(p.get('since')).toBe('S')
    expect(p.get('source')).toBe('local')
    expect(p.get('cursor')).toBe('cur')
    expect(p.get('limit')).toBe('50')
  })

  it('maps the new filters to the query', () => {
    const p = activityParams({
      areas: [],
      actor: '',
      zone: 'z1',
      action: 'cloudflare.dns.update',
      by: ' ana ',
      result: 'failed',
    })
    expect(p.get('zone')).toBe('z1')
    expect(p.get('action')).toBe('cloudflare.dns.update')
    expect(p.get('by')).toBe('ana')
    expect(p.get('result')).toBe('failed')
  })

  it('restores filters from the URL and writes changes back', async () => {
    window.history.replaceState(null, '', '/?tab=activity&fresult=failed')
    const calls = stub([item])
    renderTab()
    await waitFor(() =>
      expect(calls.some((c) => c.includes('result=failed'))).toBe(true),
    )
    expect(screen.getByRole('button', { name: 'Failed' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Failed' }))
    await waitFor(() => expect(window.location.search).toBe('?tab=activity'))
  })

  it('shows no matches with a clear action under a filter', async () => {
    window.history.replaceState(null, '', '/?fresult=partial')
    stub([])
    renderTab()
    expect(await screen.findByText('No matches')).toBeInTheDocument()
    fireEvent.click(
      screen.getAllByRole('button', {
        name: 'Clear filters',
      })[0] as HTMLElement,
    )
    expect(await screen.findByText('No activity yet')).toBeInTheDocument()
  })

  it('hides the By chip without edge.write and shows a dash', async () => {
    stub([{ ...item, actor: { name: '', kind: 'session' } }])
    renderTab()
    await screen.findByText('app.example.com')
    expect(screen.queryByLabelText('By')).toBeNull()
    expect(screen.getByText('-')).toBeInTheDocument()
  })

  it('shows the By chip to a root user', async () => {
    stub([item], { root: true })
    renderTab()
    expect(await screen.findByLabelText('By')).toBeInTheDocument()
  })

  it('exports ndjson with the active filters', async () => {
    window.history.replaceState(null, '', '/?fresult=failed')
    const calls = stub([item])
    vi.stubGlobal('URL', {
      ...URL,
      createObjectURL: () => 'blob:x',
      revokeObjectURL: () => undefined,
    })
    renderTab()
    await screen.findByText('app.example.com')
    fireEvent.click(screen.getByRole('button', { name: /Export/ }))
    fireEvent.click(await screen.findByText('NDJSON'))
    await waitFor(() =>
      expect(
        calls.some(
          (c) =>
            c.includes('/activity/export') &&
            c.includes('format=ndjson') &&
            c.includes('result=failed'),
        ),
      ).toBe(true),
    )
  })

  it('applies a saved filter and disables saving at the cap', async () => {
    const calls = stub([item], {
      saved: [
        {
          id: 's1',
          name: 'Failures',
          query: {
            zone: '',
            action: '',
            by: '',
            result: 'failed',
            since_days: 7,
          },
        },
      ],
      settings: { 'cloudflare.activity_saved_filters_max': 1 },
    })
    renderTab()
    await screen.findByText('app.example.com')
    fireEvent.click(screen.getByRole('button', { name: /Saved filters/ }))
    expect(await screen.findByText(/You can keep 1 saved/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save current' })).toBeDisabled()
    fireEvent.click(screen.getByText('Failures'))
    await waitFor(() =>
      expect(calls.some((c) => c.includes('result=failed'))).toBe(true),
    )
  })

  it('narrows by area chip', async () => {
    const calls = stub([item])
    renderTab()
    await screen.findByText('app.example.com')
    fireEvent.click(screen.getByRole('button', { name: 'Tunnels' }))
    await waitFor(() =>
      expect(calls.some((c) => c.includes('area=tunnels'))).toBe(true),
    )
  })

  it('opens the drill-down with a diff and a tab link', async () => {
    stub([item])
    const onSelect = vi.fn()
    renderTab(onSelect)
    fireEvent.click(await screen.findByText('app.example.com'))
    expect(await screen.findByText('ttl')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Open DNS' }))
    expect(onSelect).toHaveBeenCalledWith('dns')
  })

  it('shows the empty state and the unavailable note', async () => {
    stub([], 'unavailable')
    renderTab()
    expect(await screen.findByText('No activity yet')).toBeInTheDocument()
    expect(screen.getByText(/own log is unavailable/)).toBeInTheDocument()
  })

  it('labels request and sync rows instead of showing raw codes', async () => {
    const raw = 'post /api/v1/cloudflare/zones/z1/dns'
    stub([
      { ...item, id: 'a_2', action: raw, summary: `${raw} app.example.com` },
      {
        ...item,
        id: 's_1',
        area: 'sync',
        action: 'cloudflare.sync.zones',
        target: 'zones',
      },
    ])
    renderTab()
    expect(await screen.findByText('DNS change')).toBeInTheDocument()
    expect(screen.getByText('Sync run')).toBeInTheDocument()
    expect(screen.queryByText(raw)).toBeNull()
    expect(screen.queryByText('cloudflare.sync.zones')).toBeNull()
  })
})
