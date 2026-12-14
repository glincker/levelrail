import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import { activityParams } from '../../../queries/cloudflareActivity'
import ActivityTab from './ActivityTab'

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

function stub(items: unknown[], cloudflare = 'ok') {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      calls.push(url)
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

  it('narrows by area chip', async () => {
    const calls = stub([item])
    renderTab()
    await screen.findByText('Updated a DNS record')
    fireEvent.click(screen.getByRole('button', { name: 'Tunnels' }))
    await waitFor(() =>
      expect(calls.some((c) => c.includes('area=tunnels'))).toBe(true),
    )
  })

  it('opens the drill-down with a diff and a tab link', async () => {
    stub([item])
    const onSelect = vi.fn()
    renderTab(onSelect)
    fireEvent.click(await screen.findByText('Updated a DNS record'))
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
})
