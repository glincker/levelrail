import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { NodeMaintenanceCard } from './NodeMaintenanceCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('NodeMaintenanceCard', () => {
  it('lists windows and schedules a weekly draining window', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') return Promise.resolve(json({}, 201))
      if (url.includes('/settings/runtime')) {
        return Promise.resolve(json({ settings: [], restart: {} }))
      }
      return Promise.resolve(
        json({
          windows: [
            {
              id: 'w1',
              node_id: 'n1',
              starts_at: '2030-01-01T00:00:00Z',
              ends_at: '2030-01-01T02:00:00Z',
              reason: 'disk swap',
              weekly: false,
              drain: false,
              state: 'pending',
              created_at: '2026-12-13T00:00:00Z',
            },
          ],
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<NodeMaintenanceCard nodeId="n1" />)
    expect(await screen.findByText('disk swap')).toBeInTheDocument()
    const user = userEvent.setup()
    await user.click(screen.getByRole('switch', { name: 'Weekly' }))
    await user.click(screen.getByRole('switch', { name: 'Drain' }))
    await user.click(screen.getByRole('button', { name: 'Schedule' }))
    await waitFor(() => {
      const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      const body = JSON.parse(post?.[1]?.body as string) as {
        weekly: boolean
        drain: boolean
      }
      expect(body.weekly).toBe(true)
      expect(body.drain).toBe(true)
    })
  })

  it('warns when another server is in maintenance at the same time', async () => {
    const open = {
      id: 'w2',
      node_id: 'n2',
      starts_at: '2020-01-01T00:00:00Z',
      ends_at: '2099-01-01T00:00:00Z',
      weekly: false,
      drain: false,
      state: 'active',
      created_at: '2020-01-01T00:00:00Z',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.includes('/settings/runtime')) {
          return Promise.resolve(json({ settings: [], restart: {} }))
        }
        if (url === '/api/v1/maintenance') {
          return Promise.resolve(json({ windows: [open] }))
        }
        if (url.startsWith('/api/v1/nodes/n1/')) {
          return Promise.resolve(json({ windows: [] }))
        }
        return Promise.resolve(json([{ id: 'n2', name: 'web-2' }]))
      }),
    )
    renderWithQueryI18n(<NodeMaintenanceCard nodeId="n1" />)

    expect(await screen.findByText(/web-2/)).toHaveAttribute('role', 'status')
  })
})
